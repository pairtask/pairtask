package hub

import (
	"context"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// This machine's name as others see it (pairtask#557): the name its
// operator gave it, in a record its own key signs. The record changes only
// when the name does, with the next Seq, so every reader keeps the newest.

// ownName is this machine's current signed name, signing a new record when
// the operator's name differs from the one last signed. A machine nobody
// named has none: the zero record.
func (h *Hub) ownName(ctx context.Context) (pairbook.SignedName, error) {
	id := h.ownIdentity()
	if id == nil {
		return pairbook.SignedName{}, nil
	}
	self := id.Fingerprint()
	// A heartbeat, a peer session and a roster read can all ask at once:
	// one signs, the others see its record, so no two records share a Seq.
	h.ownNameMu.Lock()
	defer h.ownNameMu.Unlock()
	kept, err := h.store.MachineName(ctx, self)
	if err != nil {
		return pairbook.SignedName{}, err
	}
	name := h.pairingName()
	if !renamed(name, kept) {
		return kept, nil
	}
	return h.signOwnName(ctx, id, kept, name)
}

// ownIdentity is this machine's identity, once it has loaded and been
// published (atomically), when names can be kept; else nil.
func (h *Hub) ownIdentity() *peer.WorkspaceIdentity {
	if h.store == nil {
		return nil
	}
	ep, err := h.PairingEndpoint()
	if err != nil {
		return nil
	}
	return ep.Identity
}

// renamed: name is a real name, and not the one already signed.
func renamed(name string, kept pairbook.SignedName) bool {
	if name == "" || name == peer.DefaultPairingName {
		return false
	}
	return name != kept.Name
}

// signOwnName signs name as the next record after kept and keeps it; a name
// the record can't carry (too long, control characters) keeps the one before.
func (h *Hub) signOwnName(ctx context.Context, id *peer.WorkspaceIdentity, kept pairbook.SignedName, name string) (pairbook.SignedName, error) {
	self := id.Fingerprint()
	next, err := pairbook.SignNameWith(id, pairbook.NameRecord{Workspace: self, Name: name, Seq: kept.Seq + 1, At: h.authority.now().UnixMilli()})
	if err != nil {
		return kept, err
	}
	if next.Verify(self) != nil {
		return kept, nil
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

// keepNames keeps the name records a Pairbook passed on with its status,
// for the workspaces this machine's verified map lets it see (shown) only,
// so a directory can't fill the table with records of anyone else: each
// is checked against the workspace it is listed under, and only a newer
// verified one replaces the name kept. A bad record changes nothing.
func (h *Hub) keepNames(ctx context.Context, people []space.PersonStatus, shown map[string]bool) {
	for _, p := range people {
		for _, w := range p.Workspaces {
			if w.NameRecord == nil || !shown[w.Workspace] {
				continue
			}
			if _, err := h.store.KeepMachineName(ctx, w.Workspace, *w.NameRecord); err != nil {
				h.log.Info("machine name not kept", "workspace", protocol.ShortKey(w.Workspace), "err", err)
			}
		}
	}
}

// named gives each workspace of people its verified name.
func (h *Hub) named(ctx context.Context, people []protocol.SpacePerson) []protocol.SpacePerson {
	names := h.machineNames(ctx)
	for i := range people {
		for j := range people[i].Workspaces {
			people[i].Workspaces[j].Name = names[people[i].Workspaces[j].Workspace]
		}
	}
	return people
}

// ownNameWire is this machine's record as sessions send it, or nil while
// it has no name.
func (h *Hub) ownNameWire(ctx context.Context) []byte {
	own, err := h.ownName(ctx)
	if err != nil || own.IsZero() {
		return nil
	}
	return own.Wire()
}
