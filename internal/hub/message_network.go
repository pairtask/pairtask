package hub

import (
	"net"
	"net/netip"
	"time"
)

// The message worker alone owns this watch. While waiting out a network
// failure, compare the local addresses on each ordinary tick. Keep them
// only in memory and discard the sample when there is no failure left.
type recoveryWatch struct {
	lastTick  time.Time
	addresses map[netip.Addr]bool
}

func (w *recoveryWatch) tick(h *Hub) {
	// Compare wall times: the monotonic clock can stop during sleep.
	now := h.contactNow()
	gap := now.Sub(w.lastTick)
	w.lastTick = now
	if h.Paused() || !h.waitingForNetwork() {
		w.addresses = nil
		return
	}
	changed := w.newAddress(net.InterfaceAddrs())
	if changed || gap >= 4*MessageActiveInterval {
		h.retryOnRecovery(func(_, _ string) bool { return true })
	}
}

func (h *Hub) waitingForNetwork() bool {
	h.msgs.mu.Lock()
	defer h.msgs.mu.Unlock()
	for _, s := range h.msgs.syncs {
		if s.networkFailure() {
			return true
		}
	}
	return false
}

// A new usable address can mean a network has come up. A first sample,
// a read error or only losing an address is not evidence of recovery.
func (w *recoveryWatch) newAddress(addrs []net.Addr, err error) bool {
	if err != nil {
		return false
	}
	next := make(map[netip.Addr]bool)
	changed := false
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err != nil || !prefix.Addr().IsGlobalUnicast() {
			continue
		}
		ip := prefix.Addr().Unmap()
		next[ip] = true
		if w.addresses != nil && !w.addresses[ip] {
			changed = true
		}
	}
	w.addresses = next
	return changed
}
