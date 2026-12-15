package hub

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

func TestRoomPersonNameOnlyFromGrant(t *testing.T) {
	ctx := context.Background()
	h := newTestHub(t)
	defer h.authority.close()
	signed, self, target := retireGrantFixture()
	pin := space.Pin{Space: signed.Space, Owner: pairbook.KeyID(signed.Owner), Base: hubDirectory, JoinedAt: time.Now()}
	if err := h.store.PinSpace(ctx, pin); err != nil {
		t.Fatal(err)
	}
	v, err := h.store.KeepSpaceMap(ctx, pin.Space, signed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h.authority.activate(spaceKey(pin.Space), v)
	check := func(local, want string) {
		t.Helper()
		rooms := []protocol.RoomInfo{{People: []protocol.RoomPerson{{Contact: target, Workspace: "home"}, {Contact: "unknown"}}}}
		h.nameRoomPeople(ctx, local, rooms)
		people := rooms[0].People
		expected := protocol.RoomPerson{Contact: target, Workspace: "home", PersonName: want}
		if people[0] != expected {
			t.Fatalf("bound contact got %+v, want %+v", people[0], expected)
		}
		if people[1].PersonName != "" {
			t.Fatalf("unknown contact got name %q", people[1].PersonName)
		}
	}
	check(self, "Owner")
	expired := roomNames{}
	expired.addMap(v, self, time.UnixMilli(v.ExpiresAt))
	if len(expired) != 0 {
		t.Fatal("expired map supplied names")
	}
	check("unbound", "")
	h.authority.suspend(spaceKey(pin.Space))
	check(self, "")
}

func TestRoomPersonNameConflict(t *testing.T) {
	names := roomNames{}
	names.record("home", "Sam")
	names.record("studio", "Sam")
	names.record("home", "Lee")
	names.record("home", "Sam")
	if names["home"] != "" || names["studio"] != "Sam" {
		t.Fatal(names)
	}
}
