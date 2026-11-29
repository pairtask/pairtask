package hub

import (
	"context"
	"errors"
)

// Pause (#492): the Pairtask app's Off switch. While paused this workspace
// reaches no paired workspace and none reaches it: it dials nobody, keeps
// no relay slot, tells its Pairbooks nothing of its presence, drops its
// live links and turns message sessions away. Agents' messages to paired
// workspaces still queue, and wait; messages between local agents are
// untouched. Resuming takes relay slots again and syncs every contact at
// once. Explicit pairing and joining are the person's own requests, and
// still dial.

// errPaused: this workspace is paused, so it reaches nobody.
var errPaused = errors.New("pairtask is paused on this machine")

// SetPaused pauses or resumes, and reports whether that changed anything.
func (h *Hub) SetPaused(paused bool) bool {
	if h.paused.Swap(paused) == paused {
		return false
	}
	if paused {
		h.dropAllLive()
	} else {
		h.resume()
	}
	return true
}

// Paused reports whether the hub is paused.
func (h *Hub) Paused() bool { return h.paused.Load() }

// dropAllLive halts every live link, whichever side dialled it.
func (h *Hub) dropAllLive() {
	w := &h.live
	w.mu.Lock()
	links := make([]*liveLink, 0, len(w.links))
	for _, l := range w.links {
		links = append(links, l)
	}
	w.mu.Unlock()
	for _, l := range links {
		l.halt()
	}
}

// resume takes relay slots again and makes every contact due now, so
// messages that waited go out without waiting for the next tick.
func (h *Hub) resume() {
	select {
	case h.relayKick <- struct{}{}:
	default: // a pass is asked for already
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
		defer cancel()
		contacts, err := h.store.Contacts(ctx)
		if err != nil {
			h.log.Warn("resume: contacts unreadable", "err", err)
			return
		}
		for _, c := range contacts {
			h.markDue(c.IdentityKey)
			h.SyncMessages(c.IdentityKey)
		}
	}()
}
