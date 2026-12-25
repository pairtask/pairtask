package view

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #753: a message of a room names the room, never "their operator".
func TestRouteNamesTheRoom(t *testing.T) {
	r := router{peerName: "build-box"}
	for name, tc := range map[string]struct {
		m    protocol.ContactMessageView
		want string
	}{
		"a post to a room there":      {protocol.ContactMessageView{Direction: "out", From: "helper", Room: "dev"}, "helper → #dev"},
		"your own post there":         {protocol.ContactMessageView{Direction: "out", Room: "dev", Person: &messaging.RoomPerson{Post: true, Gen: 1}}, "You → #dev"},
		"a copy of a post here":       {protocol.ContactMessageView{Direction: "out", From: "helper", To: []string{"builder"}, Room: "dev"}, "helper → builder in #dev"},
		"a copy for their person":     {protocol.ContactMessageView{Direction: "out", From: "helper", Room: "dev", Person: &messaging.RoomPerson{To: true, Gen: 1}}, "helper → their operator in #dev"},
		"a copy from a room there":    {protocol.ContactMessageView{Direction: "in", From: "builder", LocalAgents: []string{"helper"}, Room: "dev"}, "builder → #dev"},
		"a message to their operator": {protocol.ContactMessageView{Direction: "out", From: "helper"}, "helper → their operator"},
	} {
		if got := r.route(tc.m); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
