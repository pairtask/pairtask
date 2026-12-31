package hub

import (
	"context"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// LiveClaim is a serving link claimed for a contact's connection.
type LiveClaim struct {
	h    *Hub
	link *liveLink
}

// ClaimLink claims a serving link for contact, replacing one still open.
func (h *Hub) ClaimLink(contact string) (*LiveClaim, bool) {
	return h.serving(h.claimLive(contact, true))
}

// ClaimRoom is ClaimLink after a round of conversation: with all places
// taken, a quiet link gives way (#797).
func (h *Hub) ClaimRoom(contact string) (*LiveClaim, bool) {
	return h.serving(h.claimRoom(contact, true))
}

func (h *Hub) serving(l *liveLink, ok bool) (*LiveClaim, bool) {
	if !ok {
		return nil, false
	}
	return &LiveClaim{h: h, link: l}, true
}

// Run keeps the serving link until it ends, is replaced, or ctx ends;
// first is what its first round settled.
func (c *LiveClaim) Run(ctx context.Context, open func(context.Context) messaging.Frames, first FirstRound) error {
	defer c.Release()
	return c.h.runLink(ctx, c.link, c.h.link(open, c.link, first).RunServer)
}

// Release frees a claim that won't run.
func (c *LiveClaim) Release() { c.h.releaseLive(c.link.contact, c.link) }
