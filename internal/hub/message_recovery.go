package hub

import (
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

// Only an explicit offline to online transition visible under the current
// map counts as a hint. Success still requires a session.
func (h *Hub) retryReturnedContacts(previous, current []space.PersonStatus, shown map[string]bool) {
	if len(previous) == 0 {
		return
	}
	was, now := presenceByWorkspace(previous), presenceByWorkspace(current)
	h.retryOnRecovery(func(contact, _ string) bool {
		if !shown[contact] || !now[contact] {
			return false
		}
		online, known := was[contact]
		return known && !online
	})
}

func presenceByWorkspace(people []space.PersonStatus) map[string]bool {
	online := make(map[string]bool)
	for _, person := range people {
		for _, w := range person.Workspaces {
			online[w.Workspace] = w.Online
		}
	}
	return online
}

// relayOpened is called for a newly opened slot, never a renewal. A
// reopening can help only contacts routed through this space and relay.
func (h *Hub) relayOpened(id, relay string) {
	known := h.relays.of(id) != nil
	h.relays.opened(id, time.Now())
	if known {
		h.retryOnRecovery(func(_, destination string) bool {
			route, ok := parseRelayDestination(destination)
			return ok && route.space == id && route.relay == relay
		})
	}
}

// Bring forward only the next attempt. The usual worker still checks the
// pairing, pauses and dial direction, and bounds concurrent sessions.
// matches runs under the sync lock and must not call back into the hub.
func (h *Hub) retryOnRecovery(matches func(contact, destination string) bool) {
	if h.Paused() {
		return
	}
	now := h.contactNow()
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	for contact, s := range w.syncs {
		if !s.networkFailure() || !matches(contact, s.dest) {
			continue
		}
		if !w.busy[contact] && !h.Live(contact) {
			s.retryEarlier(now)
		}
	}
}

// A hint just after a failed attempt is still useful. Keep at least the
// shortest retry interval even if the signal flaps.
func (s *MessageSync) retryEarlier(now time.Time) {
	if !s.NextAt.After(now.Add(messageBackoffMin)) || s.LastAttempt.After(now) {
		return
	}
	s.NextAt = s.LastAttempt.Add(messageBackoffMin)
	if !s.NextAt.After(now) {
		s.NextAt = time.Time{}
	}
}

func (s *MessageSync) networkFailure() bool {
	if !s.Dials || s.Failures == 0 {
		return false
	}
	switch s.LastFailure {
	case SyncUnreachable, SyncTimeout, SyncClosed:
		return true
	}
	return false
}
