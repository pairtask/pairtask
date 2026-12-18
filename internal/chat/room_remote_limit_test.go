package chat

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The broker bounds the remote list independently of the local member list.
// Only the broker knows whether a guest beyond the last visible row belongs.
func TestRoomTagsAtRemoteListingLimit(t *testing.T) {
	members := make([]protocol.RoomRemoteMember, protocol.ListedRoomMembers)
	for i := range members {
		members[i] = worker("home")
		members[i].Agent = fmt.Sprintf("agent-%02d", i)
	}
	m := tagModel(members...)
	setRemoteListing(t, m, len(members), false)
	if a := drafted(m, "@absent@study check"); a.err == "" {
		t.Error("a full but complete list accepted an unknown guest")
	}
	setRemoteListing(t, m, len(members)+3, true)
	if rows := strings.Join(m.roomRows(), "\n"); !strings.Contains(rows, "+3 more") {
		t.Error("no count for omitted guests")
	}
	if got := memberCount(m.rooms[0]); got != fmt.Sprintf("%d members", len(members)+5) {
		t.Errorf("count excludes omitted guests: %s", got)
	}
	for _, scope := range []string{"study", studyKey} {
		tag := "worker@" + scope
		wantMentions(t, sent(t, m, "@"+tag+" check"), tag)
	}
	wantMentions(t, sent(t, m, "@agent-00@home check"), "agent-00@"+homeKey)
	if a := drafted(m, "@absent check"); a.err == "" {
		t.Fatal("remote list limit disabled local membership checks")
	}
	m = tagModel(members[:len(members)-1]...)
	if a := drafted(m, "@worker@study check"); a.err == "" {
		t.Fatal("unknown guest accepted below the remote list limit")
	}
}

func setRemoteListing(t *testing.T, m *Model, total int, cut bool) {
	t.Helper()
	raw := fmt.Sprintf(`{"remote_members_total":%d,"remote_members_truncated":%t}`, total, cut)
	if err := json.Unmarshal([]byte(raw), &m.rooms[0]); err != nil {
		t.Fatal(err)
	}
}

func TestQualifiedRoomTagPreservesLongAgentID(t *testing.T) {
	member := worker("home")
	member.Agent = strings.Repeat("x", 128)
	m := tagModel(member)
	wantMentions(t, sent(t, m, "@"+member.Agent+"@home hello"), member.Agent+"@"+homeKey)
}
