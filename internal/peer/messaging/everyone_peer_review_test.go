package messaging_test

import (
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
	"testing"
)

type beforeEveryone struct{ *store.PeerMessages }

func (beforeEveryone) KeepsEveryone() bool { return false }

func TestSharedNegotiationBothDirections(t *testing.T) {
	for _, tc := range []struct {
		name              string
		dialOld, serveOld bool
		want              byte
	}{
		{"new-new", false, false, messaging.ReviewBindVersion}, {"old-new", true, false, 19}, {"new-old", false, true, 19},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own := messaging.Presence{Kind: messaging.KindBroker, Readers: []string{}}
			dial := newPresenceSide(t, sessionContact, false, own)
			serve := newPresenceSide(t, presencePeer, false, own)
			if tc.dialOld {
				dial.store = beforeEveryone{dial.store.(*store.PeerMessages)}
			}
			if tc.serveOld {
				serve.store = beforeEveryone{serve.store.(*store.PeerMessages)}
			}
			if got := exchange(t, dial, serve); got != tc.want {
				t.Fatalf("agreed %d, want %d", got, tc.want)
			}
		})
	}
}
