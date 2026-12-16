package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomReviewMachineLabels(t *testing.T) {
	m := hostedModel()
	for _, label := range []string{"", "Studio"} {
		r := protocol.RoomInfo{RemoteMembers: []protocol.RoomRemoteMember{
			{Agent: "codex-1", Workspace: label, Contact: "sha256:" + strings.Repeat("a", 64)},
			{Agent: "codex-1", Workspace: label, Contact: "sha256:" + strings.Repeat("b", 64)},
		}}
		names := m.roomMemberNames(r)
		if len(names) != 3 {
			t.Fatalf("want two machines and you, got %q", names)
		}
		if names[0] == names[1] {
			t.Errorf("indistinguishable machines: %q", names)
		}
		for _, name := range names[:2] {
			if strings.HasSuffix(name, "@") {
				t.Errorf("missing machine in %q", name)
			}
		}
	}
}

func TestRoomReviewTruncatedLocalCount(t *testing.T) {
	r := protocol.RoomInfo{MembersTotal: protocol.ListedRoomMembers + 3, MembersTruncated: true}
	for i := range protocol.ListedRoomMembers {
		r.Members = append(r.Members, fmt.Sprintf("agent-%d", i))
	}
	if got := memberCount(r); got != fmt.Sprintf("%d members", r.MembersTotal+1) {
		t.Errorf("composer says %q for %d local agents plus you", got, r.MembersTotal)
	}
}

func TestRoomReviewCountIncludesYouOnce(t *testing.T) {
	m := hostedModel()
	r := protocol.RoomInfo{
		Members:       []string{"local"},
		RemoteMembers: []protocol.RoomRemoteMember{{Agent: "remote", Workspace: "Studio", Contact: homeKey}},
		People:        []protocol.RoomPerson{{Workspace: "Studio", Contact: homeKey}},
	}
	if names := m.roomMemberNames(r); len(names) != 4 || names[3] != "you" {
		t.Errorf("mixed room bar: %q", names)
	}
	if got := memberCount(r); got != "4 members" {
		t.Errorf("mixed room count: %q", got)
	}
	if got := memberCount(protocol.RoomInfo{}); got != "1 member" {
		t.Errorf("you alone: %q", got)
	}
}
