package messaging_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

// Legacy headers cover the note and recipient but omit the review. Build
// one by attaching the ask only after signing a plain message.
func legacyReviewMessage(t *testing.T) messaging.Message {
	t.Helper()
	post := sealBaseInbound()
	post.To = []string{"reviewer"}
	post, _ = sealOperatorMessage(t, post, sealSigner{"review-person", "review-device", sessionContact})
	post.Review = consentReviewOutgoing(sessionContact, post.ID, sessionAt).Review
	return post
}

func reviewBindingReceiver(t *testing.T) *store.Store {
	t.Helper()
	ctx := t.Context()
	db := sealInboundFixture(t)
	_, err := db.ClaimPendingFor(ctx, protocol.Recipient{AgentID: "reviewer", SessionID: "offline"}, 24)
	sessionOK(t, err)
	_, err = db.PeerMessages().SetReviewGrant(ctx, sessionContact, store.ReviewGrantChange{Agents: []string{"reviewer"}, Mode: store.ReviewAuto, Publish: true, Formal: true, Now: sessionAt})
	sessionOK(t, err)
	return db
}

func TestReviewBindingRefusesUnboundBeforeImport(t *testing.T) {
	for _, tc := range []struct {
		name     string
		unsigned bool
	}{{"bare", true}, {"legacy-header", false}} {
		t.Run(tc.name, func(t *testing.T) {
			db := reviewBindingReceiver(t)
			msg := legacyReviewMessage(t)
			if tc.unsigned {
				msg.Seal = nil
			}
			a, err := db.PeerMessages().AcceptVersion(t.Context(), sessionContact, messaging.Arrival{Version: 23, Message: msg, At: sessionAt})
			requireInboundRefusal(t, a, err, messaging.ReasonInvalidSeal)
			sessionRows(t, db.PeerMessages(), 0)
		})
	}
}

func reviewBacklogRow(t *testing.T) messaging.Outgoing {
	t.Helper()
	msg := legacyReviewMessage(t)
	return messaging.Outgoing{Contact: sessionContact, ID: msg.ID, Text: msg.Text, To: msg.To, Now: sessionAt, Review: msg.Review, Seal: msg.Seal}
}

func TestReviewBindingKnownOldPeer(t *testing.T) {
	db, _ := sessionFixture(t)
	bound, err := db.PeerMessages().Admit(t.Context(), sessionContact)
	sessionOK(t, err)
	sessionOK(t, bound.SawVersion(t.Context(), 22))
	_, err = db.PeerMessages().Queue(t.Context(), reviewBacklogRow(t))
	if !errors.Is(err, store.ErrPeerTooOld) {
		t.Fatalf("v22 queue: %v", err)
	}
	sessionRows(t, db.PeerMessages(), 0)
}

func TestReviewBindingUpgradeBacklog(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version byte
		reason  string
	}{{"old-peer", 22, messaging.ReasonPeerTooOld}, {"new-peer", 23, messaging.ReasonInvalidSeal}} {
		t.Run(tc.name, func(t *testing.T) {
			db, path := sessionFixture(t)
			out := reviewBacklogRow(t)
			_, err := db.PeerMessages().Queue(t.Context(), out)
			sessionOK(t, err)
			sessionOK(t, db.Close())
			db = sessionDB(t, path)
			post := sealBaseInbound()
			post.ID = "after-review"
			post, _ = sealOperatorMessage(t, post, sealSigner{"review-person", "review-device", sessionContact})
			_, err = db.PeerMessages().Queue(t.Context(), messaging.Outgoing{Contact: sessionContact, ID: post.ID, Text: post.Text, Now: sessionAt, Seal: post.Seal})
			sessionOK(t, err)
			bound, err := db.PeerMessages().Admit(t.Context(), sessionContact)
			sessionOK(t, err)
			limit := messaging.SessionLimit
			limit.Version = tc.version
			rows, err := bound.Offer(t.Context(), sessionContact, sessionAt, limit)
			sessionOK(t, err)
			sessionEqual(t, len(rows), 1)
			sessionEqual(t, rows[0].ID, post.ID)
			refused := legacyRow(t, db, 2, out.ID)
			sessionEqual(t, refused.State, messaging.StateRefused)
			sessionEqual(t, refused.Refusal.Class, messaging.Terminal)
			sessionEqual(t, refused.Refusal.Reason, tc.reason)
			ask, found, err := db.PeerMessages().AskOutFor(t.Context(), sessionContact, out.ID)
			sessionOK(t, err)
			if !found || !ask.Settled {
				t.Fatalf("refused review remains open or missing: %+v", ask)
			}
		})
	}
}

// Sign the fixed test vector independently of the production digest helper.
func boundReviewMessage(t *testing.T) messaging.Message {
	t.Helper()
	const binding = "review-sha512:3a75bae5028944759439d1f55f4dfd00cc9d11b2ebeeb2d4dce29f607926ee3adca757a7218fe8166ff6c059a240771a55bac56f0ca6c76873cb582ceaff22fc"
	msg := legacyReviewMessage(t)
	seal, err := signing.ParseSeal(msg.Seal)
	sessionOK(t, err)
	header := seal.Header
	header.Recipients = append(header.Recipients, binding)
	slices.Sort(header.Recipients)
	msg.Seal = signing.Sign(sealTestKey("review-device"), seal.Chain, seal.RootKey, header).Marshal()
	return msg
}

func TestReviewBindingReceiverChecksBeforeStoring(t *testing.T) {
	db := reviewBindingReceiver(t)
	msg := boundReviewMessage(t)
	receive := func(m messaging.Message) messaging.Answer {
		t.Helper()
		a, err := db.PeerMessages().AcceptVersion(t.Context(), sessionContact, messaging.Arrival{Version: 23, Message: m, At: sessionAt})
		sessionOK(t, err)
		return a
	}
	altered := *msg.Review
	altered.Head = "another-head"
	changed := msg
	changed.Review = &altered
	requireInboundRefusal(t, receive(changed), nil, messaging.ReasonInvalidSeal)
	altered = *msg.Review
	altered.Formal = true
	requireInboundRefusal(t, receive(changed), nil, messaging.ReasonInvalidSeal)
	sessionRows(t, db.PeerMessages(), 0)
	requireInboundStored(t, receive(msg), nil)
	sessionRows(t, db.PeerMessages(), 1)
}
