package hub

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Holds in the pairing snapshot (#511): each contact's summary carries its
// holds, either way, and a change of any hold is announced as a pairing
// change, so the operator chat reads them without a request per contact.

// holdsRead bounds the read that checks the holds.
const holdsRead = 2 * time.Second

// contactSummary is a contact's sync, reviews waiting and holds.
func contactSummary(sync protocol.ContactSyncView, counts contactCounts, contact string) *protocol.PairingContactSummary {
	s := &protocol.PairingContactSummary{Sync: sync, ReviewsAwaiting: counts.awaiting[contact]}
	if out, ok := counts.holds.Out[contact]; ok {
		s.Held = &protocol.HeldView{Reason: protocol.HeldInboxFull, Queued: out.Queued, Since: out.Since}
	}
	if in, ok := counts.holds.In[contact]; ok {
		s.HeldFrom = &protocol.HeldFromView{Since: in.Since, Refused: in.Refused}
	}
	if w, ok := counts.waiting[contact]; ok {
		s.Waiting = &protocol.WaitingView{Queued: w.Queued, Since: w.Since}
	}
	return s
}

// checkHolds reads the holds and, when one started or ended since the
// last check, marks the pairing state changed, so the operator session
// reads the snapshot again. It runs off the Run goroutine: after each
// message session, and after a read or acknowledgment; a hold that can't
// be read now is checked next time.
func (h *Hub) checkHolds() {
	ctx, cancel := context.WithTimeout(context.Background(), holdsRead)
	defer cancel()
	holds, err := h.store.PeerMessages().HoldsNow(ctx)
	if err != nil {
		return
	}
	mark := holdsMark(holds)
	w := &h.msgs
	w.mu.Lock()
	moved := mark != w.holds
	w.holds = mark
	w.mu.Unlock()
	if moved {
		h.pairingSeen()
	}
}

// holdsDue checks the holds on a worker, after an operator's read or
// acknowledgment may have ended one.
func (h *Hub) holdsDue() {
	h.pair.workers.Go(func() { // refused once shutdown began: nothing to release
		h.checkHolds()
	})
}

// holdsMark names every hold by its contact, way and start.
func holdsMark(holds store.Holds) string {
	var names []string
	for c, out := range holds.Out {
		names = append(names, "out "+c+" "+out.Since.String())
	}
	for c, in := range holds.In {
		names = append(names, "in "+c+" "+in.Since.String())
	}
	slices.Sort(names)
	return strings.Join(names, "\n")
}
