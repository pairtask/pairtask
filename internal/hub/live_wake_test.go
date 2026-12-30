package hub

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// woken takes the link's wake token, if it has one.
func woken(l *liveLink) bool {
	select {
	case <-l.wake:
		return true
	default:
		return false
	}
}

// A round asked for while a connection's first round runs finds no link to
// wake. The link that opens next has to start with it (#790).
func TestLinkOpensWithWhatItsFirstRoundMissed(t *testing.T) {
	for name, serving := range map[string]bool{"dialer": false, "dialed side": true} {
		t.Run(name, func(t *testing.T) {
			h := newTestHub(t)
			round := func(during func()) *liveLink {
				t.Helper()
				end, ok := h.beginMessages("peer")
				if !ok {
					t.Fatal("contact busy")
				}
				during()
				end(false)
				l, ok := h.claimLive("peer", serving)
				if !ok {
					t.Fatal("no link")
				}
				return l
			}
			h.SyncMessages("peer") // the round it starts reads this itself
			l := round(func() {})
			if woken(l) {
				t.Error("a link woke for what its first round had carried")
			}
			h.releaseLive("peer", l)
			l = round(func() { h.SyncMessages("peer") })
			if !woken(l) {
				t.Error("a link opened without what was asked for during its first round")
			}
			h.releaseLive("peer", l)
		})
	}
}

// The dialer reconnects while the dialed side still holds the old link: a
// token that link took, and could no longer use, isn't lost either.
func TestReplacementLinkKeepsAnUnansweredWake(t *testing.T) {
	h := newTestHub(t)
	old, ok := h.claimLive("peer", true)
	if !ok {
		t.Fatal("no link")
	}
	end, _ := h.beginMessages("peer")
	h.SyncMessages("peer")
	if !woken(old) {
		t.Fatal("the open link wasn't woken")
	}
	end(false)
	fresh, ok := h.claimLive("peer", true)
	if !ok || !woken(fresh) {
		t.Error("the replacement lost the wake its predecessor took")
	}
}

// A link that is being replaced can still begin a round and fail in it,
// before or after its successor is registered: either way the successor gets
// the request.
func TestFailedRoundGivesItsRequestToTheReplacement(t *testing.T) {
	for name, early := range map[string]bool{"fails before the replacement": true, "fails after it": false} {
		t.Run(name, func(t *testing.T) {
			h := newTestHub(t)
			old, _ := h.claimLive("peer", true)
			h.SyncMessages("peer")
			end, ok := h.link(nil, old, FirstRound{}).Begin()
			if !ok {
				t.Fatal("contact busy")
			}
			fail := func() { end(messaging.Result{}, context.Canceled) }
			if early {
				fail()
			}
			fresh, _ := h.claimLive("peer", true)
			if !early {
				if woken(fresh) {
					t.Error("woken while the old round may still carry it")
				}
				fail()
			}
			if !woken(fresh) {
				t.Error("the replacement never heard of what the failed round took")
			}
		})
	}
}

// A control session can run between a connection's first round and its link.
// It holds the contact like any session, but carries no messages.
func TestControlSessionKeepsWhatWasAskedFor(t *testing.T) {
	h := newTestHub(t)
	end, ok := h.beginMessages("peer")
	if !ok {
		t.Fatal("contact busy")
	}
	if _, free := h.claimContact("peer"); free {
		t.Error("a control session ran beside a round")
	}
	h.SyncMessages("peer")
	end(false)
	end, ok = h.claimContact("peer")
	if !ok {
		t.Fatal("contact still busy")
	}
	if _, free := h.beginMessages("peer"); free {
		t.Error("a round ran beside a control session")
	}
	end(false)
	if l, ok := h.claimLive("peer", true); !ok || !woken(l) {
		t.Error("a control session took the request its link should open with")
	}
}

// A round carries so many of a kind and no more. One that was full asks for
// the next, for the link that is open or about to open; one that wasn't
// doesn't, so nothing goes round for ever.
func TestFullRoundAsksForAnother(t *testing.T) {
	const full = messaging.SessionMessages
	for name, c := range map[string]struct {
		r    messaging.Result
		want bool
	}{
		"nothing sent":         {messaging.Result{}, false},
		"some receipts":        {messaging.Result{ReadsSent: full - 1}, false},
		"only received":        {messaging.Result{Received: full, ReadsStored: full, IdentityReceived: full}, false},
		"full of receipts":     {messaging.Result{ReadsSent: full}, true},
		"full of answers":      {messaging.Result{ConsentOutcomesSent: full - 1, ConsentOutcomesRefused: 1}, true},
		"full of room members": {messaging.Result{RoomMembersSent: full}, true},
		"full of statements":   {messaging.Result{IdentitySent: full, IdentityMore: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHub(t)
			h.RoundOver("peer", c.r)
			l, _ := h.claimLive("peer", true)
			if got := woken(l); got != c.want {
				t.Errorf("the link that opened next woke = %t, want %t", got, c.want)
			}
			h.RoundOver("peer", c.r)
			if got := woken(l); got != c.want {
				t.Errorf("the open link woke = %t, want %t", got, c.want)
			}
		})
	}
}
