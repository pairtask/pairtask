package hub

import (
	"context"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/pairbook"
)

// This machine's name as others see it (pairtask#557): the name its
// operator gave it, in a record its own key signs. The record changes only
// when the name does, with the next Seq, so every reader keeps the newest.

// ownName is this machine's current signed name, signing a new record when
// the operator's name differs from the one last signed. A machine nobody
// named has none: the zero record.
func (h *Hub) ownName(ctx context.Context) (pairbook.SignedName, error) {
	id := h.identity
	if id == nil || h.store == nil {
		return pairbook.SignedName{}, nil
	}
	self := id.Fingerprint()
	kept, err := h.store.MachineName(ctx, self)
	if err != nil {
		return pairbook.SignedName{}, err
	}
	name := h.pairingName()
	if name == "" || name == peer.DefaultPairingName || name == kept.Name {
		return kept, nil
	}
	next, err := pairbook.SignNameWith(id, pairbook.NameRecord{Workspace: self, Name: name, Seq: kept.Seq + 1, At: h.authority.now().UnixMilli()})
	if err != nil {
		return kept, err
	}
	if next.Verify(self) != nil {
		return kept, nil // a name the record can't carry (too long, control characters): the one before stays
	}
	return h.store.KeepMachineName(ctx, self, next)
}

// machineNames are the verified names this machine knows, its own
// included, by workspace key: what every surface shows for a machine.
func (h *Hub) machineNames(ctx context.Context) map[string]string {
	out := map[string]string{}
	if h.store == nil {
		return out
	}
	if _, err := h.ownName(ctx); err != nil {
		h.log.Warn("machine name: own record unavailable", "err", err)
	}
	records, err := h.store.MachineNames(ctx)
	if err != nil {
		h.log.Warn("machine names unavailable", "err", err)
		return out
	}
	for key, r := range records {
		out[key] = r.Name
	}
	return out
}
