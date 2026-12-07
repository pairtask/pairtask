package hub

import (
	"context"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Request and join rows say what each exchange is (#276): a first pairing,
// a pairing again with an identity this side unpaired, a declared repair
// or an address move. It is display only; the ledger decides.

// unpairedSince is when this side unpaired each listed contact.
func unpairedSince(contacts []protocol.PairingContactView) map[string]*time.Time {
	out := map[string]*time.Time{}
	for _, c := range contacts {
		if c.UnpairedAt != nil {
			out[c.IdentityKey] = c.UnpairedAt
		}
	}
	return out
}

// requestView is one request as listed, with its kind.
func requestView(r peer.PairingRequest, unpaired map[string]*time.Time) protocol.PairingRequestView {
	return protocol.PairingRequestView{IdentityKey: r.IdentityKey, Name: r.Name, State: string(r.State),
		FirstPairedAt: r.FirstPairedAt, DeliveredAt: timeOrNil(r.DeliveredAt),
		Kind: string(r.Kind), RepairsUnpairedAt: unpaired[r.IdentityKey]}
}

// requestViews projects the actual pending repair decision before sorting
// and truncating. The older pairing's mirrored decision is historical,
// not permission to hide or auto-accept a new repair.
func (h *Hub) requestViews(ctx context.Context, snapshot *protocol.PairingSnapshot, requests []peer.PairingRequest) error {
	unpaired := unpairedSince(snapshot.Contacts)
	links, err := h.store.RequestLinks(ctx)
	if err != nil {
		return err
	}
	views := make([]protocol.PairingRequestView, 0, len(requests))
	for _, r := range requests {
		view := requestView(r, unpaired)
		view.OperationID, view.InviteID = links[r.IdentityKey].OperationID, links[r.IdentityKey].InviteID
		if err := h.repairRequestView(ctx, r, &view); err != nil {
			return err
		}
		views = append(views, view)
	}
	slices.SortFunc(views, pendingFirst)
	if len(views) > protocol.ListedPairingRequests {
		views, snapshot.RequestsTruncated = views[:protocol.ListedPairingRequests], true
	}
	snapshot.Requests = views
	return nil
}

func (h *Hub) repairRequestView(ctx context.Context, r peer.PairingRequest, view *protocol.PairingRequestView) error {
	if r.Kind != peer.KindRepair {
		return nil
	}
	x, found, err := h.store.Exchange(ctx, r.OperationID)
	if err != nil || !found {
		return err
	}
	if x.State != peer.ExchangeOpen {
		return nil
	}
	view.State, view.DeliveredAt, view.OperationID = string(x.Decision), timeOrNil(x.DeliveredAt), x.OperationID
	outcome, found, err := h.store.Outcome(ctx, x.OperationID)
	if err == nil && found {
		view.FirstPairedAt, view.Name = outcome.At, outcome.Name
	}
	return err
}

// joinKind adds the kind of the join's ledger exchange, once it has one.
func (h *Hub) joinKind(ctx context.Context, view *protocol.PairingJoinView, unpaired map[string]*time.Time) error {
	x, found, err := h.store.Exchange(ctx, view.OperationID)
	if err != nil || !found {
		return err
	}
	view.Kind = string(x.Kind)
	view.RepairsUnpairedAt = unpaired[x.IdentityKey]
	return nil
}
