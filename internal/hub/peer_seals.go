package hub

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

// Broker seals (#115, phase 1a): this broker seals its agents' messages
// to paired workspaces with a key its workspace key certifies, so the
// receiving side knows the message came from this workspace unaltered,
// whoever relayed it. It attests the agent as this broker knows it: all
// agents share one Unix user, so no agent key of their own would be
// private (phase 1b).

const (
	brokerCertValidity = 30 * 24 * time.Hour
	brokerCertRenew    = 24 * time.Hour
)

// brokerKey is the key this broker seals with, held in memory only; its
// certificate is valid when each message was signed, so stored seals keep
// verifying after a restart replaces it.
type brokerKey struct {
	key  ed25519.PrivateKey
	cert signing.Cert
	root ed25519.PublicKey
}

// peerSealer seals this broker's agents' messages to paired workspaces;
// nil, and the messages go unsigned, without a workspace identity.
func (h *Hub) peerSealer(ctx context.Context) store.PeerSealer {
	if h.loadIdentity(ctx) != "" {
		return nil
	}
	now := time.Now()
	if h.broker.stale(h.identity.Fingerprint(), now) {
		h.broker = newBrokerKey(h.identity, now)
	}
	return h.broker.seal
}

// workerKey is a broker key of its own for sessions' workers (#662): they
// sign pairtask's queued notices off the hub goroutine, so they never touch
// the hub's key or load the identity; the lock keeps renewals in order.
type workerKey struct {
	mu  sync.Mutex
	key *brokerKey
}

// workerSealer seals for a session's worker under the identity the hub
// goroutine loaded, nil before it has.
func (h *Hub) workerSealer() store.PeerSealer {
	id := h.sealIdentity.Load()
	if id == nil {
		return nil
	}
	return func(contact string, m messaging.Message) []byte {
		w := &h.workerKey
		w.mu.Lock()
		defer w.mu.Unlock()
		if now := time.Now(); w.key.stale(id.Fingerprint(), now) {
			w.key = newBrokerKey(id, now)
		}
		return w.key.seal(contact, m)
	}
}

func newBrokerKey(id *peer.WorkspaceIdentity, now time.Time) *brokerKey {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic("hub: no randomness for a broker key: " + err.Error())
	}
	cert := id.Certify(signing.Cert{Kind: signing.KindBroker, Subject: "broker", Key: pub, Workspace: id.Fingerprint(),
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(brokerCertValidity)})
	return &brokerKey{key: key, cert: cert, root: id.PublicKey()}
}

// stale: no key yet, one for another workspace, or one near its end.
func (b *brokerKey) stale(workspace string, now time.Time) bool {
	return b == nil || b.cert.Workspace != workspace || now.Add(brokerCertRenew).After(b.cert.NotAfter)
}

// seal signs m as this workspace's agent m.From sent it to contact, or,
// for a copy of a room post this workspace's operator or a guest wrote,
// as this workspace relaying it (#662): the relay's seal names where the
// copy goes and binds the author's own seal it carries.
func (b *brokerKey) seal(contact string, m messaging.Message) []byte {
	link := protocol.PeerLink{Receiver: contact, To: m.To, Operator: m.Operator, ReplyID: m.ReplyTo.ID, ReplyAuthor: m.ReplyTo.Author, Files: m.Files, Offers: m.Offers, Room: m.Room, Author: m.Author, Assigned: m.Assigned, Review: m.Review, Person: protocol.TagSigned(m.Person)}
	kind, id := signing.SenderAgent, m.From
	if protocol.RelayedCopy(m) {
		kind, id = signing.SenderRelay, protocol.CopyAuthorSender(m)
		link.Person, link.Origin = m.Person, m.Origin
	}
	h := signing.Header{MessageID: m.ID, SenderKind: kind, SenderID: id, Workspace: b.cert.Workspace,
		Recipients: link.Recipients(), InReplyTo: link.ReplyRef(), CreatedAt: m.CreatedAt, TextHash: signing.TextHash(m.Text)}
	return signing.Sign(b.key, []signing.Cert{b.cert}, b.root, h).Marshal()
}

// contactSealRefused checks an operator contact send's seal, the
// operator's own, carried to the contact: it must verify here and sign
// exactly this send to that contact. Nothing goes out unsigned (#662): a
// send or room post without one is refused.
func (h *Hub) contactSealRefused(ctx context.Context, msg protocol.Message) *routingError {
	if msg.Verification != nil {
		return &routingError{protocol.ErrMalformedFrame, "verification is each recipient's own and cannot be sent"}
	}
	if msg.ContactApp != "" {
		return appSendRefused(msg)
	}
	if rerr := sealPresence(msg); rerr != nil || msg.Seal == "" {
		return rerr
	}
	seal, rerr := h.ownOperatorSeal(ctx, msg.Seal)
	if rerr != nil {
		return rerr
	}
	if !contactSealSigns(seal, msg) {
		return invalidSeal("the seal signs another message")
	}
	return nil
}

// sealPresence: what goes out carries a seal, and nothing else does.
func sealPresence(msg protocol.Message) *routingError {
	signed := protocol.SignedContactOp(msg.ContactOp)
	switch {
	case msg.Seal == "" && signed:
		return errUnsigned()
	case msg.Seal != "" && !signed:
		return &routingError{protocol.ErrMalformedFrame, "only a contact send, room post or review request carries a seal"}
	}
	return nil
}

// errUnsigned refuses what would go out unsigned (#662).
func errUnsigned() *routingError {
	return &routingError{protocol.ErrUnsignedRefused, "nothing goes out unsigned: sign in with your operator key (pairtask operator identity init)"}
}

// contactSealSigns: the seal is the operator's for this very send. A room
// post's parent is checked once the store has resolved it (#662).
func contactSealSigns(seal signing.Seal, msg protocol.Message) bool {
	link := protocol.ContactSealLink(msg)
	parentFree := seal.Header.InReplyTo == ""
	switch msg.ContactOp {
	case protocol.ContactOpSend:
		link.To = peerRecipients(msg)
	case protocol.ContactOpRoomPost:
		parentFree = true // checked once the store resolved the parent
	}
	want := link.Recipients()
	frame := signing.Frame{MessageID: msg.MessageID, SenderKind: signing.SenderOperator, SenderID: protocol.OperatorID,
		Text: protocol.ContactSealText(msg), Addresses: want}
	return slices.Equal(seal.Header.Recipients, want) && parentFree && seal.Matches(frame) == nil
}

// sealBytes is a checked seal as the store keeps it; nil for none.
func sealBytes(text string) []byte {
	if text == "" {
		return nil
	}
	seal, err := protocol.DecodeSeal(text)
	if err != nil {
		return nil
	}
	return seal.Marshal()
}

// contactAcceptKey is the operator's acceptance of a contact's person key:
// one the contact signed with here, given in contact_text. Its operator
// messages verify from then on; nothing is accepted on first sight.
func (h *Hub) contactAcceptKey(ctx context.Context, req operatorRequest, auditID int64) (protocol.Message, error) {
	msg := req.msg
	if peer.ValidIdentityKey(msg.ContactText) != nil {
		return protocol.Message{}, &routingError{protocol.ErrMalformedFrame, "contact_text must be the person key: sha256: and 64 lowercase hex digits"}
	}
	err := h.store.AcceptPersonKey(ctx, msg.ContactKey, msg.ContactText, time.Now())
	switch {
	case errors.Is(err, store.ErrNoSuchPersonKey):
		return protocol.Message{}, &routingError{protocol.ErrContactRefused, "that contact never signed with that key here"}
	case errors.Is(err, store.ErrRootConflict):
		return protocol.Message{}, &routingError{protocol.ErrContactRefused, "that key is pinned here already for another workspace or role"}
	case err != nil:
		return protocol.Message{}, err
	}
	if err := h.store.FinishOperatorAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditAccepted}); err != nil {
		return protocol.Message{}, err
	}
	h.MessagesChanged(msg.ContactKey)
	return h.contactList(ctx, protocol.Message{MessageID: msg.MessageID, RequestID: msg.RequestID, ProtocolVersion: msg.ProtocolVersion,
		ContactKey: msg.ContactKey, ContactOp: msg.ContactOp}), nil
}

// contactRequireSeals is the operator's choice to refuse a contact's
// unsigned messages ("on") or take them marked unsigned ("off").
func (h *Hub) contactRequireSeals(ctx context.Context, req operatorRequest, auditID int64) (protocol.Message, error) {
	msg := req.msg
	if msg.ContactText != "on" && msg.ContactText != "off" {
		return protocol.Message{}, &routingError{protocol.ErrMalformedFrame, "contact_text must be on or off"}
	}
	if err := h.store.SetRequireSeals(ctx, msg.ContactKey, msg.ContactText == "on", time.Now()); err != nil {
		return protocol.Message{}, err
	}
	if err := h.store.FinishOperatorAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditAccepted}); err != nil {
		return protocol.Message{}, err
	}
	h.MessagesChanged(msg.ContactKey)
	return h.contactList(ctx, protocol.Message{MessageID: msg.MessageID, RequestID: msg.RequestID, ProtocolVersion: msg.ProtocolVersion,
		ContactKey: msg.ContactKey, ContactOp: msg.ContactOp}), nil
}

// pageRoots gives a contact page what the operator's client checks its
// seals against: this workspace's key, once it has one, and the roots.
func (h *Hub) pageRoots(ctx context.Context, page *protocol.ContactMessagePage) error {
	own, ok, err := h.store.IdentityFingerprint(ctx)
	if err != nil || !ok {
		return err
	}
	roots, err := h.signingRoots(ctx)
	// A person key can also be the local operator's own. Select the
	// contact's explicit decision first, including an unaccepted key.
	if page.PersonKeys != nil {
		scoped := make([]protocol.SigningRoot, 0, len(page.PersonKeys.Keys))
		for _, k := range page.PersonKeys.Keys {
			scoped = append(scoped, protocol.SigningRoot{KeyID: k.KeyID, Person: true, Workspace: page.Contact, Approved: k.Accepted})
		}
		roots = append(scoped, roots...)
	}
	page.OwnIdentity, page.SigningRoots = own, roots
	return err
}

func (h *Hub) pagePersonKeys(ctx context.Context, m protocol.Message) *protocol.PersonKeys {
	if m.ProtocolVersion < protocol.SealVersion {
		return nil
	}
	keys, err := h.store.PersonKeys(ctx, protocol.Message{ContactOp: protocol.ContactOpPersonKeys, ContactKey: m.ContactKey}, 0)
	if err != nil {
		return nil
	}
	return &keys
}

func (h *Hub) changePersonKey(ctx context.Context, req operatorRequest, auditID int64) (protocol.Message, error) {
	m := req.msg
	if err := protocol.ValidatePersonKey(m); err != nil {
		return protocol.Message{}, &routingError{protocol.ErrMalformedFrame, err.Error()}
	}
	view, err := h.store.PersonKeys(ctx, m, auditID)
	switch {
	case errors.Is(err, store.ErrPersonKeyChanged), errors.Is(err, store.ErrNoSuchPersonKey), errors.Is(err, store.ErrRootConflict):
		return protocol.Message{}, &routingError{protocol.ErrContactRefused, err.Error()}
	case err != nil:
		return protocol.Message{}, err
	}
	if auditID != 0 {
		h.MessagesChanged(m.ContactKey)
	}
	return protocol.Message{Type: protocol.TypeOperatorContactResult, MessageID: m.MessageID, ContactOp: m.ContactOp, ContactKey: m.ContactKey, ContactPage: &protocol.ContactMessagePage{Contact: m.ContactKey, PersonKeys: &view}}, nil
}

// stampPersonRoot runs on both live and recovered deliveries. The remote
// sender supplies neither a root decision nor an identity mark.
func (h *Hub) stampPersonRoot(c *Client, m protocol.Message) protocol.Message {
	m.SigningRoots = nil
	if c.ProtocolVersion < protocol.SealVersion {
		return m
	}
	if m.Remote != nil && m.Remote.Route != nil {
		return h.stampCopyRoot(m) // a room copy's author signed it, not the relay (#662)
	}
	if !m.RemoteOperator() {
		return m
	}
	seal, err := protocol.DecodeSeal(m.Seal)
	if err != nil || len(seal.Chain) != 1 {
		return m
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	root, err := h.store.DeliveryRoot(ctx, m, seal.Chain[0].Issuer)
	if err != nil {
		h.log.Error("person key unavailable", "error", err)
		root.Approved = false
		root.SelfSince = ""
		root.TasksSince = ""
	}
	m.SigningRoots = []protocol.SigningRoot{root}
	return m
}

// stampCopyRoot gives a room copy the root its author's person key has
// here, when a person signed it: the relay that carried it never stands
// in for that author's grant.
func (h *Hub) stampCopyRoot(m protocol.Message) protocol.Message {
	origin, ok := personSigned(m.Remote.Origin)
	if !ok {
		return m
	}
	author := m.Remote.Contact
	if a := m.Remote.Route.Author; a != nil {
		author = a.Contact
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	root, err := h.store.CopyRoot(ctx, m, author, origin.Chain[0].Issuer)
	if err != nil {
		h.log.Error("person key unavailable", "error", err)
		root.Approved, root.SelfSince, root.TasksSince = false, "", ""
	}
	m.SigningRoots = []protocol.SigningRoot{root}
	return m
}

// appSendRefused checks an app's contact send (#662): only a send, by the
// one app that may write here, and never with the operator's seal, which
// an app never carries. This broker signs it as that agent's.
func appSendRefused(msg protocol.Message) *routingError {
	switch {
	case msg.ContactOp != protocol.ContactOpSend:
		return &routingError{protocol.ErrMalformedFrame, "only a contact send names an app"}
	case msg.Seal != "":
		return &routingError{protocol.ErrMalformedFrame, "an app's send never carries the operator's seal"}
	case sendsHere(msg):
		return &routingError{protocol.ErrMalformedFrame, "an app's send goes to the paired workspace only, never to anyone here"}
	}
	if msg.ContactApp != protocol.DesktopApp {
		return &routingError{protocol.ErrMalformedFrame, "contact_app names no app that may write here"}
	}
	return nil
}

// personSigned is the seal in text when a person's device signed it.
func personSigned(text string) (signing.Seal, bool) {
	seal, err := protocol.DecodeSeal(text)
	if err != nil || len(seal.Chain) != 1 {
		return signing.Seal{}, false
	}
	return seal, seal.Chain[0].Kind == signing.KindDevice
}
