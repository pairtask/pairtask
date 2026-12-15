package chat

import (
	"fmt"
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
