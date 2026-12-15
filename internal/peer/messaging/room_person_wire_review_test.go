package messaging

import (
	"errors"
	"reflect"
	"testing"
)

// v17 still carries agent rooms but cannot deliver a person's part.
func TestRoomPersonWireRoundTrip(t *testing.T) {
	samples := roomMessages()
	post, copyOnly, mixed, relay := samples["plain"], samples["plain"], samples["routed-assigned"], samples["routed-author"]
	post.Person = &RoomPerson{Post: true, Gen: 2}
	copyOnly.Person = &RoomPerson{To: true, Gen: 3}
	mixed.Person = &RoomPerson{To: true, Gen: 4}
	relay.Author.Agent = ""
	relay.Person = &RoomPerson{Author: true}
	for name, m := range map[string]Message{"post": post, "copy": copyOnly, "mixed": mixed, "relay": relay} {
		t.Run(name, func(t *testing.T) {
			wire := roomWire(t, m)
			got, err := (Session{Version: RoomPersonVersion}).decodeMessage(FrameRoom, wire)
			if err != nil || !reflect.DeepEqual(got, m) {
				t.Fatalf("round trip: %+v %v", got, err)
			}
			if _, err := (Session{Version: RoomLeaveVersion}).decodeMessage(FrameRoom, wire); !errors.Is(err, ErrProtocol) {
				t.Fatalf("v17: %v", err)
			}
		})
	}
}

func TestRoomPersonWireDigestTracksMembership(t *testing.T) {
	base := roomMessages()["plain"]
	first := base
	first.Person = &RoomPerson{To: true, Gen: 1}
	for _, p := range []*RoomPerson{nil, {To: true, Gen: 2}, {Post: true, Gen: 1}} {
		other := base
		other.Person = p
		if first.Hash() == other.Hash() || RoomDigest(first) == RoomDigest(other) {
			t.Fatalf("membership lost: %+v", p)
		}
	}
}
