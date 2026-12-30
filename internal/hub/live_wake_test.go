package hub

import "testing"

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
