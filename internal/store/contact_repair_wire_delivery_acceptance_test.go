package store_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

type wireDeliveryCase struct {
	name, want string
	apply      func(*store.PeerMessages, string, string) error
}

func wireDeliveryCases() []wireDeliveryCase {
	ctx := context.Background()
	return []wireDeliveryCase{
		{"delivered", messaging.StateDelivered, func(p *store.PeerMessages, c, id string) error {
			return p.Delivered(ctx, c, id, messageAt.Add(time.Hour))
		}},
		{"read", messaging.StateRead, func(p *store.PeerMessages, c, id string) error {
			return p.PeerRead(ctx, c, id, messageAt.Add(time.Hour))
		}},
		{"refused", messaging.StateRefused, func(p *store.PeerMessages, c, id string) error {
			return p.Refused(ctx, c, messaging.Refused{ID: id, Refusal: messaging.Refuse(messaging.ReasonNotShared)})
		}},
	}
}

func wireOperatorSealer(t *testing.T) store.PeerSealer {
	t.Helper()
	device, person := admissionSigningKeys(t)
	workspace := joinKey(90)
	cert := signing.Issue(person, signing.Cert{
		Kind: signing.KindDevice, Subject: "chat", Key: device.Public().(ed25519.PublicKey), Workspace: workspace,
		NotBefore: messageAt.Add(-time.Hour), NotAfter: messageAt.Add(time.Hour),
	})
	return func(contact string, msg messaging.Message) []byte {
		link := protocol.PeerLink{Receiver: contact, To: msg.To, Files: msg.Files, Offers: msg.Offers}
		header := signing.Header{
			MessageID: msg.ID, SenderKind: signing.SenderOperator, SenderID: protocol.OperatorID, Workspace: workspace,
			Recipients: link.Recipients(), CreatedAt: msg.CreatedAt, TextHash: signing.TextHash(msg.Text),
		}
		return signing.Sign(device, []signing.Cert{cert}, person.Public().(ed25519.PublicKey), header).Marshal()
	}
}

func TestContactRepairWireAcceptanceDeliveryTargetsOnlyCurrentReusedID(t *testing.T) {
	for _, tc := range wireDeliveryCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := namespaceFixture(t)
			wireQueue(t, f, "same-out", "old outgoing")
			pairOK(t, f.db.PeerMessages().Delivered(context.Background(), f.key, "same-out", messageAt))
			namespaceRepair(t, f)
			old := namespaceEpochRows(t, f, "peer_messages", 1)
			out := messaging.Outgoing{Contact: f.key, ID: "same-out", Text: "new outgoing", To: []string{"target"}, Now: messageAt}
			out.Seal = wireOperatorSealer(t)(f.key, messaging.Message{ID: out.ID, Text: out.Text, To: out.To, CreatedAt: out.Now})
			_, err := f.db.PeerMessages().Queue(t.Context(), out)
			pairOK(t, err)
			bound := wireBound(t, f)
			limit := messaging.SessionLimit
			limit.Version = messaging.SealVersion
			offered, err := bound.Offer(context.Background(), f.key, messageAt, limit)
			pairOK(t, err)
			pairEqual(t, len(offered), 1)
			pairEqual(t, offered[0].Text, "new outgoing")
			if !reflect.DeepEqual(offered[0].Seal, out.Seal) {
				t.Fatal("current pairing lost its seal")
			}
			pairOK(t, tc.apply(bound, f.key, "same-out"))
			pairEqual(t, wireCurrentState(t, f, "same-out"), tc.want)
			if !reflect.DeepEqual(old, namespaceEpochRows(t, f, "peer_messages", 1)) {
				t.Fatal("delivery result changed retired outgoing history")
			}
		})
	}
}

func TestContactRepairWireAcceptanceOldOnlyDeliveryIDIsNoop(t *testing.T) {
	for _, tc := range wireDeliveryCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := namespaceFixture(t)
			wireQueue(t, f, "old-only", "retired outgoing")
			namespaceRepair(t, f)
			before := wireMutationSnapshot(t, f)
			pairOK(t, tc.apply(wireBound(t, f), f.key, "old-only"))
			if !reflect.DeepEqual(before, wireMutationSnapshot(t, f)) {
				t.Fatal("old-only ID changed state under new session")
			}
		})
	}
}

func TestContactRepairWireAcceptanceDirectoryStartsEmptyAndPreservesOldRows(t *testing.T) {
	f := namespaceFixture(t)
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(context.Background(), f.key, []string{"old-agent"}, messageAt))
	oldBound := wireBound(t, f)
	namespaceRepair(t, f)
	old := namespaceEpochRows(t, f, "peer_directory", 1)
	bound := wireBound(t, f)
	agents, err := bound.PeerDirectory(context.Background(), f.key)
	pairOK(t, err)
	if len(agents) != 0 {
		t.Errorf("new pairing inherited directory: %v", agents)
	}
	pairOK(t, bound.SetPeerDirectory(context.Background(), f.key, []string{"new-agent"}, messageAt))
	agents, err = bound.PeerDirectory(context.Background(), f.key)
	pairOK(t, err)
	routingSameAgents(t, agents, []string{"new-agent"})
	pairEqual(t, epochCount(t, f.raw, `SELECT count(*) FROM peer_directory WHERE pairing_epoch=2`), 1)
	if !reflect.DeepEqual(old, namespaceEpochRows(t, f, "peer_directory", 1)) {
		t.Error("directory replacement rewrote retired evidence")
	}
	_, err = oldBound.PeerDirectory(context.Background(), f.key)
	if !errors.Is(err, store.ErrFenced) {
		t.Errorf("old session directory read must be fenced, got %v", err)
	}
}
