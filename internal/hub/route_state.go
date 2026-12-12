package hub

import (
	"context"

	"github.com/pairtask/pairtask/internal/protocol"
)

// What the operator is told a link is (#585; Siamion, 2026-12-08: "no
// implicit rules", "the status should reflect exactly what is going on").
// Unpaired is a choice to detach, by either side; unreachable is a pairing
// meant to connect that can't. A shared space that grants the machine is
// shown as available, for the operator to choose, never taken for them.

// grantedRoutes are the shared spaces whose current map grants each
// machine to this one, named; none when the spaces can't be read.
func (h *Hub) grantedRoutes(ctx context.Context) map[string][]protocol.SpaceRoute {
	ep, err := h.PairingEndpoint()
	if err != nil {
		return nil
	}
	desired, err := h.desiredPeers(ctx, ep.Identity.Fingerprint())
	if err != nil {
		return nil
	}
	labels, _ := h.store.SpaceLabels(ctx)
	out := make(map[string][]protocol.SpaceRoute, len(desired))
	for w, g := range desired {
		for _, id := range g.spaces {
			out[w] = append(out[w], protocol.SpaceRoute{Space: id, Name: labels[id]})
		}
	}
	return out
}

// linkFacts are what the view's state needs beyond the view: the spaces
// granting the machine, and whether this operator detached it.
type linkFacts struct {
	routes   []protocol.SpaceRoute
	detached bool
	held     *spaceHold // lapsed maps hold it paused (#608)
}

// linkState fills view's state from its pairing, its notices and its sync.
// This side's ending is "unpaired by you" only when the operator detached
// it; a space's retirement is no one's choice and claims none (codex-1's
// review of #589).
func linkState(view *protocol.PairingContactView, facts linkFacts) {
	if view.Summary != nil {
		view.LastWorked = view.Summary.Sync.LastSuccess
	}
	switch {
	case view.UnpairedAt != nil && !facts.detached:
		return // retired, or blocked: their own fields say so
	case view.UnpairedAt != nil:
		view.State, view.UnpairedBy, view.StateSince = protocol.LinkUnpaired, protocol.UnpairedByYou, view.UnpairedAt
	case view.PeerState == protocol.LinkUnpaired:
		view.State, view.UnpairedBy, view.StateSince = protocol.LinkUnpaired, protocol.UnpairedByThem, view.PeerStateAt
	case !view.Confirmed:
		return // pending: its own fields say where it stands
	case !pairedState(view, facts.held):
		return
	}
	view.AvailableThrough = facts.routes
}

// pairedState is a confirmed, current pairing's state: paused while lapsed
// maps hold it, unreachable while failing, else connected. It says whether
// the spaces that could connect it apply, as they do while unreachable.
func pairedState(view *protocol.PairingContactView, held *spaceHold) bool {
	if heldPaused(view, held) || pausedThere(view) {
		return false
	}
	if failingNow(view) {
		view.State, view.FailingAddress, view.StateSince = protocol.LinkUnreachable, view.Destination, view.Summary.Sync.FailingSince
		return true
	}
	view.State = protocol.LinkConnected
	return false
}

// heldPaused marks view paused when lapsed maps hold its link (#608).
func heldPaused(view *protocol.PairingContactView, held *spaceHold) bool {
	if held == nil {
		return false
	}
	since := held.since
	view.State, view.PausedReason, view.StateSince, view.AvailableThrough = protocol.LinkPaused, pairbookUnreachable, &since, held.spaces
	return true
}

// pausedThere marks view paused when the peer said it is: its operator
// paused it, or its spaces hold it (#608); either way nothing flows.
func pausedThere(view *protocol.PairingContactView) bool {
	if view.PeerState != protocol.LinkPaused {
		return false
	}
	view.State, view.StateSince = protocol.LinkPaused, view.PeerStateAt
	return true
}

// failingNow: the sync's newest outcome is a failure.
func failingNow(view *protocol.PairingContactView) bool {
	return view.Summary != nil && view.Summary.Sync.Failures > 0 && view.Summary.Sync.LastFailure != ""
}
