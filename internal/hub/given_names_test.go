package hub

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Outside any one space a contact shows the name of the space its route
// goes through, else of the first that grants it and names it; a space
// that no longer grants it names it nothing.
func TestAContactsCentralNameFollowsItsRoute(t *testing.T) {
	const machine = "sha256:machine"
	relay := strings.Repeat("a", 32)
	counts := contactCounts{
		routes: map[string][]protocol.SpaceRoute{machine: {{Space: "s1"}, {Space: "s2"}, {Space: "s3"}}},
		given:  store.GivenNames{"s2": {machine: "Second"}, "s3": {machine: "Third"}, "gone": {machine: "Old"}},
	}
	through := func(space string) peer.Contact {
		return peer.Contact{IdentityKey: machine, Destination: relayRoute{space, relay, machine}.destination()}
	}
	for _, c := range []struct {
		name    string
		contact peer.Contact
		want    string
	}{
		{"direct", peer.Contact{IdentityKey: machine, Destination: "192.0.2.1:7445"}, "Second"},
		{"through a space that names it", through("s3"), "Third"},
		{"through one that doesn't", through("s1"), "Second"},
		{"through one it left", through("gone"), "Second"},
		{"another machine", peer.Contact{IdentityKey: "sha256:other"}, ""},
	} {
		if got := counts.givenName(c.contact); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
