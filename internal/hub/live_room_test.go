package hub

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

var talked = messaging.Result{Received: 1}

// fullPool is a hub with every place taken by links that opened a minute
// apart, contact-0 first; the clock is a minute after the last.
func fullPool(t *testing.T) (*Hub, []*liveLink, *time.Time) {
	h := newAddressFixture(t).h
	now := time.Now()
	h.SetPairing(PairingConfig{Clock: func() time.Time { return now }})
	links := fillLivePool(t, h)
	for i, l := range links {
		l.talked = now.Add(time.Duration(i) * time.Minute)
	}
	now = now.Add(time.Duration(len(links)) * time.Minute)
	return h, links, &now
}

func TestAQuietLinkGivesWayToAConversation(t *testing.T) {
	h, links, _ := fullPool(t)
	h.roundBegins(links[0]) // the quietest, but a round runs on it
	link := h.offerLink("new", talked).accepted()
	if link == nil || !h.Live("new") {
		t.Fatal("no place for a conversation")
	}
	messageSyncEqual(t, h.Live("contact-0"), true)
	messageSyncEqual(t, h.Live("contact-1"), false)
	messageSyncEqual(t, h.madeRoom(links[1]), true)
	h.releaseLive("contact-1", links[1]) // its connection ends now, and frees nothing twice
	messageSyncEqual(t, h.live.open, liveLinks)
}

func TestNoLinkGivesWayToMereNewsOrWhileItIsUsed(t *testing.T) {
	h, links, now := fullPool(t)
	messageSyncEqual(t, h.offerLink("new", messaging.Result{PresenceChanged: true, IdentityReceived: 1}).stands(), false)
	for _, l := range links {
		h.roundBegins(l)
		h.roundEnds(l, true)
	}
	*now = now.Add(linkQuiet)
	messageSyncEqual(t, h.offerLink("new", talked).stands(), false)
	*now = now.Add(time.Second)
	messageSyncEqual(t, h.offerLink("new", talked).stands(), true)
}

// An offer closes nothing until the contact accepts, and no two offers
// count on the same link.
func TestAnOfferClosesNothingUntilItIsAccepted(t *testing.T) {
	h, links, _ := fullPool(t)
	first, second := h.offerLink("new-1", talked), h.offerLink("new-2", talked)
	messageSyncEqual(t, first.quiet, links[0])
	messageSyncEqual(t, second.quiet, links[1])
	second.withdraw()
	messageSyncEqual(t, h.Live("contact-1"), true)
	h.roundBegins(links[0])
	h.roundEnds(links[0], true) // it talks again before the contact's answer
	if first.accepted() == nil {
		t.Fatal("another quiet link was there to give way")
	}
	messageSyncEqual(t, h.Live("contact-0"), true)
	messageSyncEqual(t, h.Live("contact-1"), false)
}

func TestARoundDropsTheKnockItAnswers(t *testing.T) {
	h := newAddressFixture(t).h
	const contact = "sha256:contact"
	call, ctx := h.startKnockForTest(contact)
	end, free := h.claimOrOwe(contact)
	messageSyncEqual(t, free, true)
	go func() {
		<-ctx.Done()
		end(false)
		h.endKnock(contact, call)
	}()
	finish, ok := h.answerMessages(contact)
	messageSyncEqual(t, ok, true)
	if _, ok := h.answerMessages(contact); ok {
		t.Fatal("two rounds at once")
	}
	finish(false)
}

func (h *Hub) startKnockForTest(contact string) (*knockCall, context.Context) {
	h.msgs.init()
	return h.startKnock(context.Background(), contact)
}

// Empty control sessions give their place back once a minute, so a notice
// right after a knock isn't held up and nobody knocks without end.
func TestAKnockLeavesTheNoticesPlaceOnceAMinute(t *testing.T) {
	h := newAddressFixture(t).h
	now := time.Now()
	h.SetPairing(PairingConfig{Clock: func() time.Time { return now }})
	const contact = "sha256:contact"
	for range 2 {
		messageSyncEqual(t, h.takeControl(contact), true)
		h.returnControl(contact)
		messageSyncEqual(t, h.takeControl(contact), true)
		h.returnControl(contact)
		messageSyncEqual(t, h.takeControl(contact), false)
		now = now.Add(messageBackoffMin)
	}
}
