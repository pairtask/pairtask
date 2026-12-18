package bridge

import (
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

type copyProof struct {
	c      *Client
	msg    protocol.Message
	issuer ed25519.PrivateKey
	origin signing.Seal
	route  messaging.Message
}

func roomCopyProof(t *testing.T, guest bool) copyProof {
	t.Helper()
	c, msg := signedGuestTask(t)
	origin, err := protocol.DecodeSeal(msg.Seal)
	if err != nil {
		t.Fatal(err)
	}
	issuer := bridgeIdentityKey("import-sender-workspace")
	msg.To, msg.Room, msg.Remote.Room = c.agentID, "", guestRoom
	route := messaging.Message{Room: guestRoom, To: []string{c.agentID}}
	origin.Header.Recipients = []string{protocol.Broadcast, signing.RoomRecipient(guestRoom)}
	if guest {
		issuer = bridgeIdentityKey("relay-host")
		route.Author = &messaging.RoomAuthor{Contact: msg.Remote.Contact, Label: "guest"}
		route.Person = &messaging.RoomPerson{Author: true}
		msg.Remote.Contact = signing.KeyID(issuer.Public().(ed25519.PublicKey))
		msg.Remote.Author, msg.Remote.AuthorPerson = "guest", true
		origin.Header.Recipients = (protocol.PeerLink{Contact: route.Author.Contact, Receiver: msg.Remote.Contact, Room: guestRoom}).Recipients()
	}
	c.roots = []protocol.SigningRoot{{Workspace: msg.Remote.Contact, KeyID: msg.Remote.Contact, Approved: true}}
	p := copyProof{c, msg, issuer, origin, route}
	p.signOrigin()
	return p
}

func (p *copyProof) signOrigin() {
	s := p.origin
	p.origin = signing.Sign(bridgeIdentityKey("import-device-original-operator-id"), s.Chain, s.RootKey, s.Header)
}

// Build the expected route independently of PeerLink's origin handling.
func (p copyProof) frame(t *testing.T) protocol.Message {
	t.Helper()
	m := p.msg
	remote := *m.Remote
	m.Remote = &remote
	fields, err := json.Marshal(map[string]any{"origin": protocol.EncodeSeal(p.origin), "route": p.route})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(fields, m.Remote); err != nil {
		t.Fatal(err)
	}
	h := p.origin.Header
	h.SenderKind = "relay"
	h.MessageID = m.Remote.MessageID
	h.Workspace = m.Remote.Contact
	h.CreatedAt = h.CreatedAt.Add(time.Second)
	h.Recipients = []string{"workspace:" + p.c.ownWorkspace, protocol.RoomRecipientPrefix + messaging.RoomDigest(p.route), fmt.Sprintf("origin-sha512:%x", sha512.Sum512(p.origin.Marshal()))}
	h.Recipients = append(h.Recipients, p.route.To...)
	broker := bridgeIdentityKey("copy-broker")
	cert := signing.Issue(p.issuer, signing.Cert{Kind: signing.KindBroker, Subject: "broker", Key: broker.Public().(ed25519.PublicKey), Workspace: h.Workspace, NotBefore: h.CreatedAt.Add(-time.Minute), NotAfter: h.CreatedAt.Add(time.Hour)})
	m.Seal = protocol.EncodeSeal(signing.Sign(broker, []signing.Cert{cert}, p.issuer.Public().(ed25519.PublicKey), h))
	return m
}

func TestRoomCopyOriginalOperatorGrant(t *testing.T) {
	for _, guest := range []bool{false, true} {
		p := roomCopyProof(t, guest)
		m := p.frame(t)
		v := p.c.verified(m).Verification
		requireBridgeState(t, v, signing.Verified)
		if !v.OperatorDelegate || v.Signer == nil {
			t.Fatalf("guest=%t: missing operator grant: %+v", guest, v)
		}
		if v.Signer.Workspace != p.origin.Header.Workspace || v.Signer.Kind != signing.SenderOperator {
			t.Fatalf("guest=%t: wrong authority %+v signer=%+v", guest, v, v.Signer)
		}
		m.Replayed = true
		m.SigningRoots[0].TasksSince = p.origin.Header.CreatedAt.Add(time.Millisecond).Format(time.RFC3339Nano)
		if p.c.verified(m).Verification.OperatorDelegate {
			t.Fatal("route timestamp granted an older post authority")
		}
	}
}

func TestRoomCopyUnknownGuestOnlyProvesRelay(t *testing.T) {
	p := roomCopyProof(t, true)
	m := p.frame(t)
	m.SigningRoots = nil
	v := p.c.verified(m).Verification
	requireBridgeState(t, v, signing.Verified)
	if v.OperatorDelegate || v.Signer == nil {
		t.Fatalf("expected relay without delegation: %+v", v)
	}
	if v.Signer.Kind != "relay" || v.Signer.Workspace != m.Remote.Contact {
		t.Fatalf("unexpected relay authority %+v signer=%+v", v, v.Signer)
	}
}

func TestRoomCopyRejectsSubstitution(t *testing.T) {
	p := roomCopyProof(t, false)
	original := p.frame(t)
	p.origin.Header.Recipients = []string{protocol.Broadcast, signing.RoomRecipient("different")}
	p.signOrigin()
	swapped := p.frame(t)
	requireBridgeState(t, p.c.verified(swapped).Verification, signing.Invalid)
	swapped.Seal = original.Seal
	requireBridgeState(t, p.c.verified(swapped).Verification, signing.Invalid)
	original.Remote.Room = "different"
	requireBridgeState(t, p.c.verified(original).Verification, signing.Invalid)
}

func TestRoomCopyRequiresAddressedReader(t *testing.T) {
	p := roomCopyProof(t, true)
	p.route.To = []string{"another-agent"}
	requireBridgeState(t, p.c.verified(p.frame(t)).Verification, signing.Invalid)
}

// Both originals verify separately and name exactly the same message.
// Only the digest in the route distinguishes the two.
func TestRoomCopyBindsExactOriginBytes(t *testing.T) {
	p := roomCopyProof(t, false)
	first := p.frame(t)
	p.origin.Header.CreatedAt = p.origin.Header.CreatedAt.Add(-time.Second)
	p.signOrigin()
	second := p.frame(t)
	requireBridgeState(t, p.c.verified(second).Verification, signing.Verified)
	second.Seal = first.Seal
	requireBridgeState(t, p.c.verified(second).Verification, signing.Invalid)
}

func TestRoomCopyGrantRequiresStrictlyLaterSeal(t *testing.T) {
	for _, guest := range []bool{false, true} {
		p := roomCopyProof(t, guest)
		// The wire seal has millisecond precision. A tie cannot prove the
		// operator signed after opting in, even on a later delivery.
		signed := p.origin.Header.CreatedAt
		for _, offset := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
			m := p.frame(t)
			m.SigningRoots[0].TasksSince = signed.Add(offset).Format(time.RFC3339Nano)
			v := p.c.verified(m).Verification
			requireBridgeState(t, v, signing.Verified)
			if v.OperatorDelegate != (offset < 0) {
				t.Fatalf("guest=%t grant offset=%s: delegated=%t", guest, offset, v.OperatorDelegate)
			}
		}
	}
}
