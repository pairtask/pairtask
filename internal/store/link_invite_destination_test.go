package store_test

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

// An invite keeps the address its links point to (#494): the Desktop
// listens there while the invite is valid.
func TestAnInviteKeepsItsDestination(t *testing.T) {
	v := linkInviteOf(peer.InviteForOne, 1, time.Hour, secret16(1))
	v.Destination = "203.0.113.7:7446"
	f := newLinkFixture(t, v)
	if got := f.invite().Destination; got != v.Destination {
		t.Fatalf("destination %q, want %q", got, v.Destination)
	}
}

// An invite made before invites kept one reads as "".
func TestAnOlderInviteHasNoDestination(t *testing.T) {
	f := newLinkFixture(t, linkInviteOf(peer.InviteForOne, 1, time.Hour, secret16(2)))
	if got := f.invite().Destination; got != "" {
		t.Fatalf("destination %q, want none", got)
	}
}
