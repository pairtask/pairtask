package hub

import (
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
)

// An invite's links are read again only for the address it was made for;
// one from before invites kept their address takes any.
func TestInviteLinksOnlyForTheirOwnDestination(t *testing.T) {
	made := peer.LinkInvite{Destination: "203.0.113.7:7446"}
	if err := sameDestination(made, "203.0.113.7:7446"); err != nil {
		t.Fatal(err)
	}
	if err := sameDestination(made, "198.51.100.2:7446"); !errors.Is(err, errOtherDestination) {
		t.Fatalf("another address: %v", err)
	}
	if err := sameDestination(peer.LinkInvite{}, "198.51.100.2:7446"); err != nil {
		t.Fatalf("an older invite: %v", err)
	}
}
