package hub

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/space"
)

var errNoPlace = errUnreachable{space.RelayRefusal{Reason: space.RelayWorkspaceFull}}

// squeezed is a hub with links to "a", "b" and "c", all through one relay
// and opened in that order, that has a message waiting for the contact want.
type squeezedHub struct {
	h     *Hub
	links map[string]*liveLink
	now   time.Time
	want  string
}

func newSqueezedHub(t *testing.T) *squeezedHub {
	t.Helper()
	f := newAddressFixture(t)
	f.joined(t)
	s := &squeezedHub{h: f.h, links: map[string]*liveLink{}, now: time.Now(), want: f.key}
	s.h.SetPairing(PairingConfig{Clock: func() time.Time { return s.now }})
	for _, contact := range []string{"a", "b", "c"} {
		s.h.places.take(relayLeg{testRelay, contact})
		s.links[contact], _ = s.h.claimLive(contact, false)
		s.now = s.now.Add(time.Second)
	}
	s.h.places.take(relayLeg{testRelay, s.want})()
	_, err := s.h.store.PeerMessages().Queue(context.Background(), messaging.Outgoing{Contact: s.want, ID: "waits", Text: "hello", Now: s.now})
	hubOK(t, err)
	s.now = s.now.Add(squeezeQuiet)
	return s
}

func (s *squeezedHub) makePlace(err error) bool {
	return s.h.door(s.want).makePlace(context.Background(), err)
}

func (s *squeezedHub) wantLive(t *testing.T, want string) {
	t.Helper()
	got := ""
	for _, contact := range []string{"a", "b", "c"} {
		if s.h.Live(contact) {
			got += contact
		}
	}
	messageSyncEqual(t, got, want)
}

func TestAQuietLinkClosesAtARelayWithFewPlaces(t *testing.T) {
	s := newSqueezedHub(t)
	messageSyncEqual(t, s.makePlace(errNoPlace), true)
	s.wantLive(t, "bc")
	messageSyncEqual(t, s.h.madeRoom(s.links["a"]), true)

	if _, ok := s.h.claimLive("a", false); ok {
		t.Error("the link came back and took the place again")
	}
	if _, ok := s.h.claimLive("direct", false); !ok {
		t.Error("the bound is on links that don't use the relay")
	}
	s.now = s.now.Add(squeezeTime)
	if _, ok := s.h.claimLive("a", false); !ok {
		t.Error("the bound never ends")
	}
}

// The knock that found no place had scheduled the next one a minute later.
func TestTheKnockThatFoundNoPlaceGoesAgain(t *testing.T) {
	s := newSqueezedHub(t)
	var later func()
	s.h.SetSpaceTiming(SpaceTiming{Now: func() time.Time { return s.now }, After: func(_ time.Duration, fire func()) func() bool {
		later = fire
		return func() bool { return true }
	}})
	d := s.h.door(s.want)
	d.countKnock()
	messageSyncEqual(t, d.knockDue(), false)
	messageSyncEqual(t, s.makePlace(errNoPlace), true)
	messageSyncEqual(t, d.knockDue(), false) // the closed link isn't gone yet
	later()
	messageSyncEqual(t, d.knockDue(), true)
	messageSyncEqual(t, s.h.asked.has(s.want), true)
}

func TestOnlyAFullWorkspaceClosesALink(t *testing.T) {
	s := newSqueezedHub(t)
	for _, err := range []error{
		errUnreachable{space.ErrRelayDeclined},
		errUnreachable{space.ErrRelayOffline},
		errUnreachable{space.ErrRelayNoAccept},
		errUnreachable{space.RelayRefusal{Reason: space.RelayTooManyAttempts}},
		errUnreachable{space.RelayRefusal{Reason: space.RelaySpaceFull}},
		errUnreachable{errGaveWay},
	} {
		if s.makePlace(err) {
			t.Errorf("a link closed after %v", err)
		}
	}
	s.wantLive(t, "abc")
}

func TestNoLinkClosesWithoutAMessage(t *testing.T) {
	s := newSqueezedHub(t)
	hubOK(t, s.h.store.PeerMessages().Delivered(context.Background(), s.want, "waits", s.now))
	messageSyncEqual(t, s.makePlace(errNoPlace), false)
	s.wantLive(t, "abc")
}

func TestLinksInUseStay(t *testing.T) {
	s := newSqueezedHub(t)
	s.h.roundBegins(s.links["a"])
	s.h.roundBegins(s.links["b"])
	s.h.roundEnds(s.links["b"], true)
	messageSyncEqual(t, s.makePlace(errNoPlace), true)
	s.wantLive(t, "ab")
	s.now = s.now.Add(squeezeEvery)
	s.h.roundEnds(s.links["b"], true)
	messageSyncEqual(t, s.makePlace(errNoPlace), false)
	s.wantLive(t, "ab")
}

func TestOneLinkClosesInAMinute(t *testing.T) {
	s := newSqueezedHub(t)
	messageSyncEqual(t, s.makePlace(errNoPlace), true)
	messageSyncEqual(t, s.makePlace(errNoPlace), false)
	s.wantLive(t, "bc")
	s.now = s.now.Add(squeezeEvery)
	messageSyncEqual(t, s.makePlace(errNoPlace), true)
	s.wantLive(t, "c")
}

// With many connections known the relay may just not have noticed the last
// closes yet.
func TestNoLinkClosesWhenTheUsualLimitIsNear(t *testing.T) {
	s := newSqueezedHub(t)
	for range squeezeBelow {
		s.h.places.take(relayLeg{testRelay, ""})
	}
	messageSyncEqual(t, s.makePlace(errNoPlace), false)
	s.wantLive(t, "abc")
}

func TestALinkAtAnotherRelayStays(t *testing.T) {
	s := newSqueezedHub(t)
	s.h.places.take(relayLeg{"another", s.want})()
	messageSyncEqual(t, s.makePlace(errNoPlace), false)
	s.wantLive(t, "abc")
}

func hubOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// MessageSyncStatus asks for live links while it holds the message state,
// so registering a link must not wait for that state: both would hang.
func TestALinkOpensWhileTheMessageStateIsHeld(t *testing.T) {
	s := newSqueezedHub(t)
	s.h.msgs.mu.Lock()
	defer s.h.msgs.mu.Unlock()
	registered := make(chan struct{})
	go func() {
		s.h.registerLive(linkWish{"new", false})
		close(registered)
	}()
	select {
	case <-registered:
	case <-time.After(5 * time.Second):
		t.Fatal("the link waits for the message state")
	}
}
