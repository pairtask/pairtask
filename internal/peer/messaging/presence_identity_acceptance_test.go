package messaging_test

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

type identityWithoutPresenceStore interface {
	v12PeerStore
	messaging.IdentityStore
}

type identityWithoutPresence struct{ identityWithoutPresenceStore }

// Identity rides only over presence: a store with identity but no presence
// agrees 12 either way round (case by codex-1).
func TestIdentityRequiresPresenceCapability(t *testing.T) {
	old := newPresenceSide(t, sessionContact, true, messaging.Presence{Kind: messaging.KindDesktop})
	modern := newPresenceSide(t, presencePeer, true, messaging.Presence{Kind: messaging.KindBroker})
	old.store = identityWithoutPresence{old.store.(identityWithoutPresenceStore)}
	if version := exchange(t, old, modern); version != messaging.RefsVersion {
		t.Fatalf("identity-only dialer agreed version %d", version)
	}
	if version := exchange(t, modern, old); version != messaging.RefsVersion {
		t.Fatalf("identity-only server agreed version %d", version)
	}
}
