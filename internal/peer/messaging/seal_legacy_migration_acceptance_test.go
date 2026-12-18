package messaging_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

type legacyMigrationFixture struct {
	a              *store.Store
	aBound, bBound *store.PeerMessages
	oldB           legacySealPeer
}

func newLegacyMigrationFixture(t *testing.T) legacyMigrationFixture {
	t.Helper()
	a, _ := sessionFixture(t)
	b, _ := sessionFixture(t)
	ctx := context.Background()
	if err := a.SetRequireSeals(ctx, sessionContact, true, sessionAt); err != nil {
		t.Fatal(err)
	}
	aBound, err := a.PeerMessages().Admit(ctx, sessionContact)
	if err != nil {
		t.Fatal(err)
	}
	bBound, err := b.PeerMessages().Admit(ctx, sessionContact)
	if err != nil {
		t.Fatal(err)
	}
	return legacyMigrationFixture{a, aBound, bBound, legacySealPeer{bBound}}
}

func legacyRow(t *testing.T, db *store.Store, count int, id string) messaging.Row {
	t.Helper()
	for _, row := range legacyUserRows(t, db, count) {
		if row.ID == id {
			return row
		}
	}
	t.Fatalf("row %q missing", id)
	return messaging.Row{}
}

// The migration assertions concern user messages. A session can also
// queue pairtask's automatic signing-upgrade notice to that contact.
func legacyUserRows(t *testing.T, db *store.Store, want int) []messaging.Row {
	t.Helper()
	rows, _, err := db.PeerMessages().Page(context.Background(), sessionContact, 0, 64)
	if err != nil {
		t.Fatal(err)
	}
	users := make([]messaging.Row, 0, len(rows))
	for _, row := range rows {
		if row.From != messaging.SystemSender {
			users = append(users, row)
		}
	}
	if len(users) != want {
		t.Fatalf("user message rows = %d, want %d", len(users), want)
	}
	return users
}

// A current sender cannot emulate v9 by stripping its own seal. Exercise
// negotiation on the real link and inject the legacy sender's bare
// arrival at the receiving store with that negotiated version.
func (f legacyMigrationFixture) receiveV9(t *testing.T, id string, n uint64) messaging.Answer {
	t.Helper()
	sessionSuccess(t, sessionExchange(t, f.aBound, f.oldB, 0))
	msg := messaging.Message{ID: id, N: n, Text: "legacy sender", CreatedAt: sessionAt}
	answer, err := f.aBound.AcceptVersion(t.Context(), sessionContact, messaging.Arrival{Version: 9, Message: msg, At: sessionAt})
	sessionOK(t, err)
	return answer
}

func TestSealLegacyMigrationAcceptanceUpgradeAndDowngrade(t *testing.T) {
	f := newLegacyMigrationFixture(t)
	first := f.receiveV9(t, "old-b-to-a", 1)
	if !first.Stored {
		t.Fatalf("first legacy arrival refused: %+v", first)
	}
	assertUnsignedLegacyRow(t, legacyRow(t, f.a, 1, "old-b-to-a"))
	_, err := f.a.PeerMessages().Queue(t.Context(), messaging.Outgoing{Contact: sessionContact, ID: "known-old", Text: "never sent", Now: sessionAt, Seal: []byte("signed")})
	if !errors.Is(err, store.ErrPeerTooOld) {
		t.Fatalf("known v9 contact: %v", err)
	}
	legacyUserRows(t, f.a, 1)

	// Negotiating support for seals ends the receive-side migration grace.
	sessionSuccess(t, sessionExchange(t, f.aBound, f.bBound, 0))
	refused := f.receiveV9(t, "downgraded-b-to-a", 2)
	requireInboundRefusal(t, refused, nil, messaging.ReasonInvalid)
	legacyUserRows(t, f.a, 1)

	sessionOK(t, f.a.SetRequireSeals(t.Context(), sessionContact, false, sessionAt))
	relaxed := f.receiveV9(t, "relaxed-b-to-a", 3)
	if !relaxed.Stored {
		t.Fatalf("legacy arrival after policy change refused: %+v", relaxed)
	}
	assertUnsignedLegacyRow(t, legacyRow(t, f.a, 2, "relaxed-b-to-a"))
}

func assertUnsignedLegacyRow(t *testing.T, row messaging.Row) {
	t.Helper()
	if row.Direction != messaging.DirIn || len(row.Seal) != 0 {
		t.Fatalf("legacy message appeared signed: %+v", row)
	}
}
