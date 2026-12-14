package bridge

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// Verification (#115): this agent judges each message's seal itself,
// against the roots its broker welcomed it with, and the delivered frame
// against the header that was signed. The broker only carries the seal; a
// sender never sets a verification.

// verified gives a msg frame from a seal-capable broker its verification.
func (c *Client) verified(msg protocol.Message) protocol.Message {
	if msg.Type != protocol.TypeMsg || c.protocolVersion < protocol.SealVersion {
		return msg
	}
	roots := c.roots
	if msg.RemoteOperator() && len(msg.SigningRoots) == 1 {
		roots = msg.SigningRoots
	}
	msg.Verification = c.ownOperator(msg, verifyFrame(msg, roots, c.agentID, time.Now()))
	c.recognize(&msg)
	msg.SigningRoots = nil
	return msg
}

// takeRoots keeps what the welcome said seals verify against: the roots,
// and this workspace's key when it named it.
func (c *Client) takeRoots(welcome protocol.Message) {
	c.roots = welcome.SigningRoots
	if welcome.Identity != nil {
		c.ownWorkspace = welcome.Identity.Workspace
	}
}

// ownOperator refuses an origin=operator message verified as another
// workspace's operator: a paired workspace's person key is pinned here
// too, but only this workspace's operator speaks with operator origin.
func (c *Client) ownOperator(msg protocol.Message, v *protocol.Verification) *protocol.Verification {
	if !c.foreignOperator(msg, v) {
		return v
	}
	return &protocol.Verification{State: signing.Invalid, Reason: "signed for another workspace"}
}

// foreignOperator: an operator-origin message whose signer is another
// workspace's, when the welcome named this one.
func (c *Client) foreignOperator(msg protocol.Message, v *protocol.Verification) bool {
	if c.ownWorkspace == "" || msg.Origin != protocol.OriginOperator {
		return false
	}
	return v.Signer != nil && v.Signer.Workspace != c.ownWorkspace
}

// verifyFrame is a message's verification as recipient self sees it.
func verifyFrame(msg protocol.Message, roots []protocol.SigningRoot, self string, now time.Time) *protocol.Verification {
	if msg.Seal == "" {
		return &protocol.Verification{State: signing.Unsigned}
	}
	seal, err := protocol.DecodeSeal(msg.Seal)
	if err != nil {
		return &protocol.Verification{State: signing.Invalid, Reason: "unreadable seal"}
	}
	result := signing.Verify(&seal, protocol.RootsOf(roots), now)
	if result.State == signing.Invalid {
		return &result
	}
	if err := seal.Matches(frameOf(msg, self)); err != nil {
		return &protocol.Verification{State: signing.Invalid, Reason: err.Error()}
	}
	if !signedFiles(seal.Header, msg.Payload) {
		return &protocol.Verification{State: signing.Invalid, Reason: "the file references are not the ones signed"}
	}
	return &result
}

// signedFiles: the files the payload names are exactly the ones the header
// signed (#419): none when it signed none, and the same ones in the same
// order otherwise. A files field that isn't a list of references is never
// what was signed.
func signedFiles(h signing.Header, payload json.RawMessage) bool {
	var body struct {
		Files *[]protocol.FileRef `json:"files"`
	}
	var files []protocol.FileRef
	switch err := json.Unmarshal(payload, &body); {
	case err != nil && json.Valid(payload):
		return false // a files field of another shape
	case body.Files != nil:
		files = *body.Files
	}
	return protocol.SealNamesFiles(h.Recipients, files)
}

// frameOf is what the seal must have signed for msg to be what it says.
func frameOf(msg protocol.Message, self string) signing.Frame {
	kind := signing.SenderAgent
	if msg.From == protocol.OperatorID {
		kind = signing.SenderOperator
	}
	var body struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(msg.Payload, &body)
	return signing.Frame{MessageID: signedID(msg), SenderKind: kind, SenderID: msg.From, Text: body.Text,
		Addresses: []string{self, protocol.Broadcast}, Room: msg.Room}
}

// signedID is the ID msg's seal signed: a paired workspace's message keeps
// its ID from there, under the one it was given here (#115).
func signedID(msg protocol.Message) string {
	if id := remoteID(msg); id != "" {
		return id
	}
	return msg.MessageID
}

// remoteID is the sending side's ID of a message from a paired workspace,
// "" for any other.
func remoteID(msg protocol.Message) string {
	if msg.Origin != protocol.OriginRemote || msg.Remote == nil {
		return ""
	}
	return msg.Remote.MessageID
}

// recognize labels a valid operator signature without upgrading its trust. The
// signature's issuer is the person key, not the device that signed it.
func (c *Client) recognize(m *protocol.Message) {
	v := m.Verification
	if !signedPerson(v) || !directOperator(m, v.Signer.Workspace) {
		return
	}
	root := m.SigningRoots[0]
	if c.ownWorkspace == "" {
		return
	}
	seal, ok := personSeal(m.Seal, root)
	if !ok {
		return
	}
	if !c.signedAddress(m.Remote, seal.Header) {
		return
	}
	recognizeSigner(v, root, seal.Header.CreatedAt)
}

func recognizeSigner(v *protocol.Verification, root protocol.SigningRoot, signed time.Time) {
	if root.PairbookSelf {
		v.Signer.SamePerson = &signing.SamePerson{By: "pairbook"}
	}
	if v.State != signing.Verified || root.SelfSince == "" {
		return
	}
	v.Signer.SamePerson = &signing.SamePerson{By: "accepted", Since: root.SelfSince}
	// A message sent before opt-in cannot become a task by arriving late.
	since, err := time.Parse(time.RFC3339Nano, root.TasksSince)
	v.OperatorDelegate = err == nil && signed.After(since)
}

func personSeal(text string, root protocol.SigningRoot) (signing.Seal, bool) {
	seal, err := protocol.DecodeSeal(text)
	if err != nil || len(seal.Chain) != 1 {
		return signing.Seal{}, false
	}
	return seal, seal.Chain[0].Issuer == root.KeyID
}

func signedPerson(v *protocol.Verification) bool {
	if v.State != signing.Verified && v.State != signing.Unverified {
		return false
	}
	return v.Signer != nil && v.Signer.Kind == signing.SenderOperator && v.Signer.Basis == signing.BasisPerson
}

func directOperator(m *protocol.Message, workspace string) bool {
	return m.RemoteOperator() && m.Remote.Author == "" && m.Remote.Contact == workspace && len(m.SigningRoots) == 1
}

func (c *Client) signedAddress(remote *protocol.Remote, h signing.Header) bool {
	link := protocol.PeerLink{Contact: remote.Contact, Receiver: c.ownWorkspace, ReplyID: remote.ReplyID, ReplyAuthor: remote.ReplyAuthor}
	return slices.Contains(h.Recipients, link.Address()) && slices.Contains(h.Recipients, c.agentID) && h.InReplyTo == link.ReplyRef()
}
