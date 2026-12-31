package hub

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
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
	h.knockUntilDropped(t, contact)
	finish, ok := h.answerMessages(contact)
	messageSyncEqual(t, ok, true)
	if _, ok := h.answerMessages(contact); ok {
		t.Fatal("two rounds at once")
	}
	finish(false)
}

// knockUntilDropped holds contact as a knock does whose session gets no
// answer.
func (h *Hub) knockUntilDropped(t *testing.T, contact string) {
	call, ctx := h.door(contact).startKnock(context.Background())
	end, free := h.door(contact).claimOrOwe()
	messageSyncEqual(t, free, true)
	go func() {
		<-ctx.Done()
		end(false)
		h.door(contact).endKnock(call)
	}()
}

// A knock that began as a link opened doesn't hold up the link's rounds.
func TestALinksRoundDropsAKnockToo(t *testing.T) {
	h := newAddressFixture(t).h
	const contact = "sha256:contact"
	h.knockUntilDropped(t, contact)
	l, ok := h.claimLive(contact, true)
	messageSyncEqual(t, ok, true)
	_, ok = h.link(nil, l, FirstRound{}).Begin()
	messageSyncEqual(t, ok, true)
}

// An unpair doesn't wait for a knock that began before it.
func TestANoticeTakesOverFromAKnock(t *testing.T) {
	h := newAddressFixture(t).h
	const contact = "sha256:contact"
	h.knockUntilDropped(t, contact)
	end, ok := h.claimForNotice(store.NoticeDue{Contact: contact, Gen: 1})
	messageSyncEqual(t, ok, true)
	_, ok = h.claimForNotice(store.NoticeDue{Contact: contact, Gen: 1}) // no knock runs: it waits
	messageSyncEqual(t, ok, false)
	end(false)
}

// While a replaced link still closes, more than all places are taken: closing
// a quiet one would gain nothing.
func TestNoLinkGivesWayWhileAReplacedOneStillCloses(t *testing.T) {
	h, links, _ := fullPool(t)
	if _, ok := h.claimLive("contact-1", true); !ok {
		t.Fatal("reconnect refused")
	}
	messageSyncEqual(t, h.offerLink("new", talked).stands(), false)
	_, served := h.claimRoom("new", true)
	messageSyncEqual(t, served, false)
	h.releaseLive("contact-1", links[1])
	messageSyncEqual(t, h.live.open, liveLinks)
	messageSyncEqual(t, len(h.live.links), liveLinks)
	_, served = h.claimRoom("new", true) // now there is a place to gain
	messageSyncEqual(t, served, true)
}

// A second knock leaves the first where a round finds it.
func TestOnlyOneKnockAtAContactAtATime(t *testing.T) {
	h := newAddressFixture(t).h
	const contact = "sha256:contact"
	first, ctx := h.door(contact).startKnock(context.Background())
	second, _ := h.door(contact).startKnock(ctx)
	messageSyncEqual(t, second == nil, true)
	messageSyncEqual(t, h.msgs.doors[contact].running, first)
	h.door(contact).endKnock(first)
	next, _ := h.door(contact).startKnock(context.Background())
	messageSyncEqual(t, next != nil, true)
	h.door(contact).endKnock(next)
}

// Empty control sessions give their place back, so a notice after a knock
// isn't held up. Past their own bound they keep it: nobody knocks without
// end, and this side stops well before the other side minds.
func TestKnocksLeaveTheNoticesPlaceUpToABound(t *testing.T) {
	h := newAddressFixture(t).h
	now := time.Now()
	h.SetPairing(PairingConfig{Clock: func() time.Time { return now }})
	const contact = "sha256:contact"
	for range 2 {
		for n := range emptiesPerMinute {
			messageSyncEqual(t, h.door(contact).knockDue(), n < knocksPerMinute)
			messageSyncEqual(t, h.takeControl(contact), true)
			h.door(contact).returnControl()
		}
		messageSyncEqual(t, h.takeControl(contact), true) // a notice still has its place
		messageSyncEqual(t, h.takeControl(contact), false)
		now = now.Add(messageBackoffMin)
	}
	for range emptiesPerMinute + 1 {
		messageSyncEqual(t, h.takeControl(contact), true)
		h.door(contact).returnControl()
	}
	messageSyncEqual(t, h.takeControl(contact), false)
}
