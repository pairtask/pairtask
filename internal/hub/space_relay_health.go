package hub

import (
	"errors"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// relayHealth is how each space's listen slot stands (desktop#138): a
// slot that can't open keeps peers from reaching this workspace through
// that space, while the window said "Connected". Written by ServeRelays,
// read by the space list.
type relayHealth struct {
	mu     sync.Mutex
	spaces map[string]protocol.SpaceRelayHealth
}

// opened: space's slot is open now; a run of failures ends.
func (r *relayHealth) opened(space string, at time.Time) {
	r.set(space, protocol.SpaceRelayHealth{LastOpen: &at})
}

// failed: space's slot couldn't open; the run's start and the last open
// are kept, the cause is the latest.
func (r *relayHealth) failed(space string, err error, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.spaces[space]
	if h.FailingSince == nil {
		h.FailingSince = &at
	}
	h.Cause = relayCause(err)
	r.setLocked(space, h)
}

// forget drops what is known of spaces no longer listened in: left,
// hosted, or paused. Nil forgets every space.
func (r *relayHealth) forget(keep map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for space := range r.spaces {
		if !keep[space] {
			delete(r.spaces, space)
		}
	}
}

// of is space's slot health, nil when none is kept.
func (r *relayHealth) of(space string) *protocol.SpaceRelayHealth {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.spaces[space]
	if !ok {
		return nil
	}
	return &h
}

func (r *relayHealth) set(space string, h protocol.SpaceRelayHealth) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setLocked(space, h)
}

func (r *relayHealth) setLocked(space string, h protocol.SpaceRelayHealth) {
	if r.spaces == nil {
		r.spaces = map[string]protocol.SpaceRelayHealth{}
	}
	r.spaces[space] = h
}

// relayCause is a failure as the window words it: a class, never the
// error's text, which can carry hosts.
func relayCause(err error) string {
	switch {
	case errors.Is(err, errNoRelays):
		return protocol.RelayCauseNoRelay
	case timedOut(err):
		return protocol.RelayCauseTimeout
	}
	return protocol.RelayCauseUnreachable
}
