package peer

import (
	"testing"
	"time"
)

// Normalizing an invite's options keeps its destination, whatever its kind.
func TestNormalizedOptionsKeepTheDestination(t *testing.T) {
	for _, o := range []LinkInviteOptions{
		{Kind: InviteForOne, Destination: "203.0.113.7:7446"},
		{Kind: InviteOpen, MaxUses: 3, TTL: 2 * time.Hour, Destination: "203.0.113.7:7446"},
	} {
		n, err := o.normalized()
		if err != nil {
			t.Fatal(err)
		}
		if n.Destination != o.Destination {
			t.Fatalf("%s: destination %q", o.Kind, n.Destination)
		}
	}
}
