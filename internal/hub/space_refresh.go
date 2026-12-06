package hub

import (
	"context"
	"crypto"
	"errors"
	"net/http"
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

// Refreshing a space's map (Pairbook v1): fetch the current map from the
// space's directory, then keep it as any map is kept (verified against the
// pin and the durable mark, then active). An explicit 403 from that
// directory suspends its map; other outages keep it until expiry. A
// verified successful refresh clears the suspension.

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

func (h *Hub) refreshSpace(ctx context.Context, id string) ([]func(string), error) {
	if h.spaces == nil || h.store == nil {
		return nil, errSpacesOff
	}
	pin, ok, err := h.store.SpacePin(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("hub: space " + id + " isn't pinned here")
	}
	d, err := h.mapDirectory(pin.Base)
	if err != nil {
		return nil, err
	}
	mark, err := h.store.SpaceMapMark(ctx, id)
	if err != nil {
		return nil, err
	}
	m, err := d.Map(ctx, pin)
	if err != nil {
		var refusal *space.Refusal
		if errors.As(err, &refusal) && refusal.Status == http.StatusForbidden {
			notify, suspended := h.suspendSpaceMap(ctx, pin, mark)
			return notify, errors.Join(err, suspended)
		}
		return nil, err
	}
	notify, err := h.keepSpaceMap(ctx, id, m, &pin)
	if err != nil {
		return nil, err
	}
	h.refreshLabel(ctx, d, pin)
	return notify, nil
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
