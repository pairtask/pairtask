package bridge

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// Room copies (#662): a paired workspace carries a room post to this one
// under two seals. Its relay seal, by that workspace's broker, binds where
// the copy went (this workspace, the agents it is to, the room, who wrote
// it) and the exact bytes of the author's own seal, which travels beside
// it. The author's seal says who wrote it: the copy counts as the author's
// only when that seal verifies here too; otherwise it is the relay's word.

// roomCopy: a message from a paired workspace that carries its author's
// seal beside the relay's.
func roomCopy(msg protocol.Message) bool {
	return msg.Origin == protocol.OriginRemote && msg.Remote != nil && msg.Remote.Route != nil
}

// copyCheck is one copy being judged: the frame, its two seals and who
// reads it.
type copyCheck struct {
	msg           protocol.Message
	self          reader
	relay, origin signing.Seal
	originBytes   []byte
	text          string
	now           time.Time
}

// verifyCopy is a room copy's verification: invalid unless the relay's
// seal holds under the sending workspace's key and signed exactly this
// copy and its author's seal; then the author's, when the author's seal
// verifies here, or the relay's, when it holds but its key isn't known
// here.
func verifyCopy(msg protocol.Message, roots copyRoots, self reader, now time.Time) *protocol.Verification {
	c, bad := readCopy(msg, self, now)
	if bad != nil {
		return bad
	}
	if v := c.relayHolds(roots.host); v != nil {
		return v
	}
	return c.author(roots.origin)
}

// copyRoots are what a copy's two seals verify against: the relay under
// its workspace's key, the author under the root found for that author.
type copyRoots struct{ host, origin []protocol.SigningRoot }

// readCopy decodes a copy's two seals.
func readCopy(msg protocol.Message, self reader, now time.Time) (copyCheck, *protocol.Verification) {
	if msg.Seal == "" {
		return copyCheck{}, &protocol.Verification{State: signing.Unsigned}
	}
	relay, err := protocol.DecodeSeal(msg.Seal)
	if err != nil {
		return copyCheck{}, invalidCopy("unreadable seal")
	}
	c := copyCheck{msg: msg, self: self, relay: relay, text: frameText(msg.Payload), now: now}
	if msg.Remote.Origin == "" {
		return c, nil // a post that reached its relay unsigned: only the relay's word
	}
	if c.originBytes, err = protocol.DecodeSealBytes(msg.Remote.Origin); err != nil {
		return copyCheck{}, invalidCopy("unreadable original seal")
	}
	if c.origin, err = signing.ParseSeal(c.originBytes); err != nil {
		return copyCheck{}, invalidCopy("unreadable original seal")
	}
	return c, nil
}

func invalidCopy(reason string) *protocol.Verification {
	return &protocol.Verification{State: signing.Invalid, Reason: reason}
}

// relayHolds: the relay's seal verifies under the sending workspace's own
// key and signed this copy, to this reader, with these files and this
// original; nil when it does.
func (c copyCheck) relayHolds(roots []protocol.SigningRoot) *protocol.Verification {
	h := c.relay.Header
	if h.SenderKind != signing.SenderRelay || h.Workspace != c.msg.Remote.Contact {
		return invalidCopy("not a relay of the sending workspace")
	}
	if !c.carriable() {
		return invalidCopy("a room copy names no room it could carry")
	}
	if _, id := c.authorSender(); h.SenderID != id {
		return invalidCopy("relayed as another sender")
	}
	if r := signing.Verify(&c.relay, protocol.RootsOf(roots), c.now); r.State != signing.Verified {
		return invalidCopy("relay seal does not verify: " + r.Reason)
	}
	if !c.signedHere(h) {
		return invalidCopy("relayed for another copy or reader")
	}
	if !signedFiles(h, c.msg.Payload) {
		return invalidCopy("the file references are not the ones signed")
	}
	return nil
}

// carriable: the copy names a room and a route a room may carry, so its
// relay's seal binds them: a room digest exists for it.
func (c copyCheck) carriable() bool {
	r := c.msg.Remote.Route
	m := messaging.Message{To: r.To, Room: c.msg.Remote.Room, Author: r.Author, Assigned: r.Assigned, Person: r.Person}
	return messaging.ValidRoom(m.Room) && messaging.RoomDigest(m) != ""
}

// signedHere: the relay signed this message and text, for this
// workspace, the route the frame names and this reader in it.
func (c copyCheck) signedHere(h signing.Header) bool {
	same := h.MessageID == c.msg.Remote.MessageID && h.TextHash == signing.TextHash(c.text)
	return same && c.link().Binds(h) && c.addressed()
}

// addressed: the copy is to this reader, an agent among its recipients.
func (c copyCheck) addressed() bool {
	return slices.Contains(c.msg.Remote.Route.To, c.self.agent)
}

// link is the route the relay must have signed.
func (c copyCheck) link() protocol.PeerLink {
	m, r := c.msg, c.msg.Remote.Route
	return protocol.PeerLink{Contact: m.Remote.Contact, Receiver: c.self.workspace, To: r.To, Operator: r.Operator,
		Room: m.Remote.Room, Author: r.Author, Assigned: r.Assigned, Person: r.Person, Origin: c.originBytes,
		Files: payloadFiles(m.Payload), Offers: payloadOffers(m.Payload), ReplyID: m.Remote.ReplyID, ReplyAuthor: m.Remote.ReplyAuthor}
}

// author is the copy's verification once its relay holds: its author's,
// when the author's seal verifies here and signed this post; the relay's
// when that seal holds but its key isn't pinned here; invalid otherwise.
func (c copyCheck) author(roots []protocol.SigningRoot) *protocol.Verification {
	if len(c.originBytes) == 0 {
		return c.relayed()
	}
	if !c.originSigned() {
		return invalidCopy("the original seal is not this post's")
	}
	r := signing.Verify(&c.origin, protocol.RootsOf(roots), c.now)
	switch {
	case r.State == signing.Invalid:
		return invalidCopy("original seal: " + r.Reason)
	case r.State == signing.Verified && r.Signer.Workspace == c.authorWorkspace():
		return &r
	}
	return c.relayed()
}

// relayed: what the relay's seal alone proves, the sending workspace.
func (c copyCheck) relayed() *protocol.Verification {
	h := c.relay.Header
	return &protocol.Verification{State: signing.Verified, Reason: "the author's key is not known here",
		Signer: &signing.Signer{Kind: signing.SenderRelay, ID: h.SenderID, Workspace: h.Workspace, Basis: signing.BasisWorkspace, KeyID: c.relay.KeyID}}
}

// authorWorkspace is where the post was written: the sending workspace,
// or the guest it relays.
func (c copyCheck) authorWorkspace() string {
	if a := c.msg.Remote.Route.Author; a != nil {
		return a.Contact
	}
	return c.msg.Remote.Contact
}

// originSigned: the author's seal signed this post, by this author, with
// this text, in this room: as the sending workspace's own post to the
// room, or as a guest's post to that workspace's room.
func (c copyCheck) originSigned() bool {
	h := c.origin.Header
	if !c.byAuthor(h) {
		return false
	}
	if c.msg.Remote.Route.Author != nil {
		return c.guestOriginal(h)
	}
	return h.MessageID == c.msg.Remote.MessageID && c.hostOriginal(h) && signedFiles(h, c.msg.Payload)
}

// byAuthor: the header names the copy's author, from the author's
// workspace, with this text.
func (c copyCheck) byAuthor(h signing.Header) bool {
	kind, id := c.authorSender()
	sender := h.SenderKind == kind && h.SenderID == id
	return sender && h.Workspace == c.authorWorkspace() && h.TextHash == signing.TextHash(c.text)
}

// authorSender is who the author's seal must name: the operator, or the
// agent that wrote it.
func (c copyCheck) authorSender() (kind, id string) {
	agent := c.msg.From
	if a := c.msg.Remote.Route.Author; a != nil {
		agent = a.Agent
	}
	if agent == "" || agent == protocol.OperatorID {
		return signing.SenderOperator, protocol.OperatorID
	}
	return signing.SenderAgent, agent
}

// hostOriginal: the sending workspace's post to its room, to everyone
// there or to this reader.
func (c copyCheck) hostOriginal(h signing.Header) bool {
	f := signing.Frame{MessageID: h.MessageID, SenderKind: h.SenderKind, SenderID: h.SenderID, Text: c.text,
		Addresses: []string{protocol.Broadcast, c.self.agent}, Room: c.msg.Remote.Room}
	return c.origin.Matches(f) == nil
}

// guestOriginal: a guest's post to the sending workspace's room, signed
// for that workspace and room as any guest's post is.
func (c copyCheck) guestOriginal(h signing.Header) bool {
	link := protocol.PeerLink{Contact: c.authorWorkspace(), Receiver: c.msg.Remote.Contact, Room: c.msg.Remote.Room,
		Files: payloadFiles(c.msg.Payload), Offers: payloadOffers(c.msg.Payload)}
	return slices.Equal(h.Recipients, link.Recipients())
}

// frameText is a payload's text, "" for one without.
func frameText(payload []byte) string {
	var body struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(payload, &body)
	return body.Text
}
