package hub

import (
	"fmt"
	"testing"
)

// fillLinks opens as many links as a side may hold, dialed and served in turn.
func fillLinks(t *testing.T, h *Hub) []*liveLink {
	t.Helper()
	links := make([]*liveLink, liveLinks)
	for i := range links {
		l, ok := h.claimLive(fmt.Sprintf("peer-%d", i), i%2 == 1)
		if !ok {
			t.Fatalf("link %d of %d was refused", i+1, liveLinks)
		}
		links[i] = l
	}
	return links
}

func wantLink(t *testing.T, h *Hub, contact string, serving, want bool) {
	t.Helper()
	l, ok := h.claimLive(contact, serving)
	if ok != want {
		t.Fatalf("a link with %s, serving %v: open %v, want %v", contact, serving, ok, want)
	}
	if ok {
		h.releaseLive(contact, l)
	}
}

// A relay counts a workspace's connections whichever side dialed them, so
// the links' limit does too (#797): a full side opens and accepts no more
// until one of either kind ends.
func TestDialedAndServedLinksShareOneLimit(t *testing.T) {
	for _, serving := range []bool{false, true} {
		t.Run(fmt.Sprintf("serving %v", serving), func(t *testing.T) {
			h := newTestHub(t)
			links := fillLinks(t, h)
			wantLink(t, h, "one-more", serving, false)
			for i, l := range links[:2] { // one dialed, one served
				h.releaseLive(l.contact, l)
				wantLink(t, h, "one-more", serving, true)
				links[i], _ = h.claimLive(l.contact, l.serving)
				wantLink(t, h, "one-more", serving, false)
			}
		})
	}
}

// A peer that reconnects gets its place back even when all are taken.
func TestAFullSideStillLetsAPeerReconnect(t *testing.T) {
	h := newTestHub(t)
	links := fillLinks(t, h)
	old := links[1]
	fresh, ok := h.claimLive(old.contact, true)
	if !ok || !old.halted() {
		t.Fatalf("the reconnection was taken: %v, the old link was told to stop: %v", ok, old.halted())
	}
	h.releaseLive(old.contact, old)
	wantLink(t, h, "one-more", true, false)
	h.releaseLive(fresh.contact, fresh)
	wantLink(t, h, "one-more", true, true)
}
