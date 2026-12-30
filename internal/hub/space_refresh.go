package hub

import (
	"context"
	"crypto"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// Refreshing a space's map (Pairbook v1): fetch the current map from the
// space's directory, then keep it as any map is kept (verified against the
// pin and the durable mark, then active). The directory's own refusal
// suspends its map; anything else that fails, a proxy's 403 included, is an
// outage and keeps it until expiry. A verified successful refresh clears
// the suspension.

var errSpacesOff = errors.New("hub: spaces aren't configured")

// RefreshSpace fetches and keeps id's current map.
func (h *Hub) RefreshSpace(ctx context.Context, id string) error {
	k := spaceKey(id)
	unlock := h.authority.lockRefresh(k)
	notify, err := h.refreshSpace(ctx, id)
	h.authority.noteRefresh(k, err)
	unlock()
	h.authority.tell(notify, k)
	return err
}

type mapRefresh struct {
	pin  space.Pin
	dir  space.MapDirectory
	mark pairbook.Mark
}

func (h *Hub) refreshSpace(ctx context.Context, id string) ([]func(string), error) {
	r, err := h.prepareRefresh(ctx, id)
	if err != nil {
		return nil, err
	}
	m, err := r.dir.Map(ctx, r.pin)
	if err != nil {
		return h.refreshFailed(ctx, r, err)
	}
	notify, err := h.keepSpaceMap(ctx, id, m, &r.pin)
	if err == nil {
		h.refreshLabel(ctx, r.dir, r.pin)
	}
	if errors.Is(err, pairbook.ErrNotYetValid) {
		h.rereadWhenDated(spaceKey(id), time.UnixMilli(m.IssuedAt))
	}
	return notify, err
}

// rereadLeast keeps a clock that is being set back from reading a map again
// and again.
const rereadLeast = time.Second

// rereadWhenDated reads k's directory again once this machine's clock
// reaches issued, the date of a map it just refused as not yet valid
// (#792): a clock a second behind then costs a second, not the time to the
// next pass. The map is checked in full again, no less strictly. One dated
// further ahead than a pass away is left to the passes.
func (h *Hub) rereadWhenDated(k spaceKey, issued time.Time) {
	a := h.authority
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopReread(k) // it was for the map this one replaces
	wait := max(issued.Sub(a.timing.Now()), rereadLeast)
	if a.closed || wait >= refreshEvery {
		return
	}
	a.rereads[k] = a.timing.After(wait, func() { h.rereadSpace(k) })
	h.log.Info("space map is dated ahead of this machine's clock; reading it again then", "space", string(k), "wait", wait)
}

// rereadSpace reads k alone, not in a pass, where another space's slow
// directory would come first. A map it takes is followed by what a pass
// does after the maps, as it may be the first to bind this workspace.
func (h *Hub) rereadSpace(k spaceKey) {
	r := h.refresher
	if r == nil || !h.authority.beginCall() {
		return
	}
	defer h.authority.endCall()
	if h.RefreshSpace(r.ctx, string(k)) != nil || !h.boundHere(string(k)) {
		return
	}
	h.renewAddress(r.ctx, string(k))
	if pin, ok, err := h.store.SpacePin(r.ctx, string(k)); err == nil && ok {
		_ = h.publishAgents(r.ctx, pin)
	}
}

// stopReread ends k's timer, if any; a.mu held.
func (a *spaceAuthority) stopReread(k spaceKey) {
	if stop := a.rereads[k]; stop != nil {
		stop()
		delete(a.rereads, k)
	}
}

func (h *Hub) prepareRefresh(ctx context.Context, id string) (mapRefresh, error) {
	if h.spaces == nil || h.store == nil {
		return mapRefresh{}, errSpacesOff
	}
	pin, ok, err := h.store.SpacePin(ctx, id)
	if err != nil {
		return mapRefresh{}, err
	}
	if !ok {
		return mapRefresh{}, errors.New("hub: space " + id + " isn't pinned here")
	}
	return h.refreshRequest(ctx, pin)
}

func (h *Hub) refreshRequest(ctx context.Context, pin space.Pin) (mapRefresh, error) {
	dir, err := h.mapDirectory(pin.Base)
	if err != nil {
		return mapRefresh{}, err
	}
	mark, err := h.store.SpaceMapMark(ctx, pin.Space)
	return mapRefresh{pin: pin, dir: dir, mark: mark}, err
}

func (h *Hub) refreshFailed(ctx context.Context, r mapRefresh, err error) ([]func(string), error) {
	var refusal *space.Refusal
	if errors.As(err, &refusal) && refusal.Denied() {
		notify, suspended := h.suspendSpaceMap(ctx, r.pin, r.mark)
		return notify, errors.Join(err, suspended)
	}
	return nil, err
}

// rosterLabel reads the space's label with its roster and answers the one
// kept after: the Pairbook's now, or the last one when it can't say.
func (h *Hub) rosterLabel(net, local context.Context, pin space.Pin) string {
	if d, err := h.mapDirectory(pin.Base); err == nil {
		h.refreshLabel(net, d, pin)
	}
	return h.keptLabel(local, pin.Space)
}

// keptLabel is id's kept label, or "".
func (h *Hub) keptLabel(ctx context.Context, id string) string {
	labels, err := h.store.SpaceLabels(ctx)
	if err != nil {
		return ""
	}
	return labels[id]
}

// refreshLabel keeps the space's label as its Pairbook gives it now (#515).
// A caption only: a Pairbook that can't answer leaves the kept one, and
// the refresh succeeds.
func (h *Hub) refreshLabel(ctx context.Context, d space.MapDirectory, pin space.Pin) {
	lr, ok := d.(space.LabelReader)
	if !ok {
		return
	}
	label, err := lr.Label(ctx, pin)
	if err == nil {
		_, err = h.store.KeepSpaceLabel(ctx, pin.Space, label, time.Now())
	}
	if err != nil {
		h.log.Info("spaces: label not refreshed", "space", pin.Space, "err", err)
	}
}

// mapDirectory is the v1 client for base, signing as this workspace.
func (h *Hub) mapDirectory(base string) (space.MapDirectory, error) {
	ep, err := h.PairingEndpoint()
	if err != nil {
		return nil, err
	}
	return h.spaces.Maps(base, ep.Identity)
}

// SpaceRefreshError is why id's last refresh failed, or "" after a
// successful one.
func (h *Hub) SpaceRefreshError(id string) string {
	return h.authority.refreshError(spaceKey(id))
}

func (a *spaceAuthority) noteRefresh(k spaceKey, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil {
		delete(a.refused, k)
		a.stopReread(k)
		return
	}
	a.refused[k] = err.Error()
}

// refusedByDirectory: k is suspended after an explicit directory refusal.
func (a *spaceAuthority) refusedByDirectory(k spaceKey) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.forbidden[k]
}

func (a *spaceAuthority) refreshError(k spaceKey) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.refused[k]
}

// defaultMaps is the real v1 client.
func defaultMaps(cfg SpaceConfig) func(base string, signer crypto.Signer) (space.MapDirectory, error) {
	return func(base string, signer crypto.Signer) (space.MapDirectory, error) {
		return space.NewClient(base, signer, space.Options{HTTP: cfg.HTTP, Now: cfg.Clock})
	}
}
