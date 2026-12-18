package store_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Check the serialized listing, including the distinction between agents
// and people on the same machine and the exclusion of retired pairings.
func TestRemoteMemberListingReportsOnlyCurrentAgents(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	key := f.contacts[0]
	ctx := t.Context()
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, key))
	add := func(agent string, offset int) {
		t.Helper()
		_, err := f.raw.Exec(`INSERT INTO room_remote_members(room_id,contact,agent_id,pairing_epoch,joined_at)
 SELECT ?,identity_key,?,pairing_epoch+?,'2026-01-01T00:00:00Z' FROM peer_contacts WHERE identity_key=?`, copyRoom, agent, offset, key)
		pairOK(t, err)
	}
	add("absent", 1)
	for i := 1; i < protocol.ListedRoomMembers; i++ {
		add(fmt.Sprintf("helper-%02d", i), 0)
	}
	for extra := 0; extra <= 2; extra++ {
		if extra > 0 {
			add(fmt.Sprintf("zz-%d", extra), 0)
		}
		list, err := f.db.Rooms(ctx)
		pairOK(t, err)
		pairEqual(t, len(list.Rooms), 1)
		row := list.Rooms[0]
		pairEqual(t, row.PeopleTotal, 1)
		pairEqual(t, len(row.RemoteMembers), protocol.ListedRoomMembers)
		pairEqual(t, row.RemoteMembers[0].Agent, "helper-01")
		pairEqual(t, row.RemoteMembers[len(row.RemoteMembers)-1].Agent, "worker")
		raw, err := json.Marshal(row)
		pairOK(t, err)
		var wire struct {
			Total int  `json:"remote_members_total"`
			Cut   bool `json:"remote_members_truncated"`
		}
		pairOK(t, json.Unmarshal(raw, &wire))
		pairEqual(t, wire.Total, protocol.ListedRoomMembers+extra)
		pairEqual(t, wire.Cut, extra > 0)
	}
}
