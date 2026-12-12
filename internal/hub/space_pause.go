package hub

import (
	"context"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

// A space-made link whose spaces' Pairbooks can't be reached (#607, #608;
// Siamion, 2026-12-12: "it is normal that people will be using their
// laptops across different networks"): its pairing is kept, but a lapsed
// map can't prove the grant still stands, so the link is paused. Messages
// wait, and no session opens either way, until a current map grants it
// again, which resumes it by itself; map_retry reads the maps now. A
// direct pairing, or one another current map grants, isn't affected.

// errSpacePaused refuses a session with a link its spaces hold paused.
var errSpacePaused = errors.New("paused: no current map of its spaces grants it; it resumes once its space's Pairbook answers with one that does")

// pairbookUnreachable is a link's PausedReason while lapsed maps hold it.
const pairbookUnreachable = "pairbook_unreachable"

// spaceHold is what lapsed maps grant a workspace: the spaces, and when
// the newest of their maps lapsed.
type spaceHold struct {
	since  time.Time
	spaces []protocol.SpaceRoute
}

// lapsedGrants are the workspaces self's lapsed, unrefused maps grant,
// from each space no current map speaks for.
func (h *Hub) lapsedGrants(ctx context.Context, self string) (map[string]spaceHold, error) {
	pins, err := h.store.SpacePins(ctx)
	if err != nil {
		return nil, err
	}
	labels, _ := h.store.SpaceLabels(ctx)
	out := map[string]spaceHold{}
	for _, pin := range pins {
		if _, active := h.SpaceAuthority(pin.Space); active {
			continue // a current map speaks for it, in desiredPeers
		}
		v, found, err := h.store.LapsedSpaceMap(ctx, pin.Space)
		if err != nil || !found {
			continue // unreadable or refused: it holds nothing
		}
		holdFrom(out, v, self, protocol.SpaceRoute{Space: pin.Space, Name: labels[pin.Space]})
	}
	return out, nil
}

// holdFrom adds what v, as of its own validity, granted self to out.
func holdFrom(out map[string]spaceHold, v pairbook.VerifiedMap, self string, route protocol.SpaceRoute) {
	peers, err := v.Peers(self, time.UnixMilli(v.ExpiresAt-1))
	if err != nil {
		return
	}
	lapsed := time.UnixMilli(v.ExpiresAt)
	for _, p := range peers {
		hold := out[p.Workspace]
		hold.spaces = append(hold.spaces, route)
		if lapsed.After(hold.since) {
			hold.since = lapsed
		}
		out[p.Workspace] = hold
	}
}

// spaceHeld is contact's hold when its link is paused: space-made, no
// current map grants it, and a lapsed one still does.
func (h *Hub) spaceHeld(ctx context.Context, contact string) (spaceHold, bool, error) {
	ep, err := h.PairingEndpoint()
	if err != nil || h.store == nil {
		return spaceHold{}, false, nil
	}
	managed, err := h.store.SpaceManagedContact(ctx, contact)
	if err != nil || !managed {
		return spaceHold{}, false, err
	}
	self := ep.Identity.Fingerprint()
	desired, err := h.desiredPeers(ctx, self)
	if _, granted := desired[contact]; granted || err != nil {
		return spaceHold{}, false, err
	}
	held, err := h.lapsedGrants(ctx, self)
	hold, paused := held[contact]
	return hold, paused, err
}

// mapRetry: map_retry, the operator's Resume: read again now the maps of
// the spaces that hold contact paused, and say how each went.
func (h *Hub) mapRetry(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	hold, paused, err := h.spaceHeld(ctx, r.Contact)
	switch {
	case err != nil:
		return spaceStep{}, spaceRefusal(err.Error())
	case !paused:
		return spaceStep{}, spaceRefusal("nothing to retry: no space holds that link paused")
	}
	return spaceStep{space: hold.spaces[0].Space, job: func(net, _ context.Context) (*protocol.SpaceResult, error) {
		out := &protocol.SpaceResult{Retried: []protocol.SpaceRetry{}}
		for _, route := range hold.spaces {
			out.Retried = append(out.Retried, retried(route, h.RefreshSpace(net, route.Space)))
		}
		return out, nil
	}}, nil
}

func retried(route protocol.SpaceRoute, err error) protocol.SpaceRetry {
	if err != nil {
		return protocol.SpaceRetry{Space: route.Space, Error: err.Error()}
	}
	return protocol.SpaceRetry{Space: route.Space, OK: true}
}

func init() { spaceOps[protocol.SpaceOpMapRetry] = (*Hub).mapRetry }

// spaceFenced: contact is space-made and no current map grants it, so no
// traffic flows, whatever a lapsed map would show or a reconcile decide
// (codex-1's review of #610: a map that withdraws it, read by Resume,
// must not reopen it until the reconcile retires it).
func (h *Hub) spaceFenced(ctx context.Context, contact string) (bool, error) {
	ep, err := h.PairingEndpoint()
	if err != nil || h.store == nil {
		return false, nil
	}
	managed, err := h.store.SpaceManagedContact(ctx, contact)
	if err != nil || !managed {
		return false, err
	}
	desired, err := h.desiredPeers(ctx, ep.Identity.Fingerprint())
	_, granted := desired[contact]
	return !granted || err != nil, err
}

// heldGrants are what lapsed maps grant now, for the views; none when they
// can't be read.
func (h *Hub) heldGrants(ctx context.Context) map[string]spaceHold {
	ep, err := h.PairingEndpoint()
	if err != nil || h.store == nil {
		return nil
	}
	held, err := h.lapsedGrants(ctx, ep.Identity.Fingerprint())
	if err != nil {
		h.log.Warn("contacts: lapsed space grants unavailable", "err", err)
	}
	return held
}

// heldNow is contact's hold for its view: a space-made link that no
// current map grants and a lapsed one does.
func (c contactCounts) heldNow(contact string) *spaceHold {
	hold, held := c.held[contact]
	if !held || !c.spaceOnly(contact) {
		return nil
	}
	return &hold
}

// spaceOnly: a space made contact's link, and no current map grants it.
func (c contactCounts) spaceOnly(contact string) bool {
	return c.managed[contact] && len(c.routes[contact]) == 0
}

// spaceHeldNow: contact's link is paused by lapsed maps, so a live link
// admitted before they lapsed goes no further (#608). Unknown counts as
// held: a round that can't tell waits for the next.
func (h *Hub) spaceHeldNow(contact string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	fenced, err := h.spaceFenced(ctx, contact)
	return fenced || err != nil
}

// holdNow brings contact's hold up to date before a control session, so
// the peer learns of one that began since the last reconcile (#608).
// A contact no space made, or one that can't be read, is left as it is.
func (h *Hub) holdNow(ctx context.Context, contact string) {
	if h.store == nil {
		return
	}
	managed, err := h.store.SpaceManagedContact(ctx, contact)
	if err != nil || !managed {
		return
	}
	fenced, err := h.spaceFenced(ctx, contact)
	if err != nil {
		return
	}
	_, held, err := h.spaceHeld(ctx, contact)
	if err != nil || fenced && !held {
		return // neither granted nor held: the reconcile's to retire
	}
	if _, err := h.spaceHoldLocked(ctx, contact, held); err != nil {
		h.log.Warn("space hold", "contact", contact, "err", err)
	}
}

// spaceHoldLocked is spaceHold under the contacts lock, which installs,
// activations and retirements also take.
func (h *Hub) spaceHoldLocked(ctx context.Context, contact string, held bool) (bool, error) {
	h.authority.contactsMu.Lock()
	defer h.authority.contactsMu.Unlock()
	return h.spaceHold(ctx, contact, held)
}
