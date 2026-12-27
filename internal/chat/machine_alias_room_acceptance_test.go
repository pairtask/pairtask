package chat

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestMachineAliasesRoomRefusesCrossKindCollisionBeforeFallback(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		name := "complete-list"
		if truncated {
			name = "partial-list"
		}
		t.Run(name, func(t *testing.T) {
			m := tagModel(worker("Workshop"))
			m.pairing.snapshot.Contacts[0].LocalName = ""
			m.pairing.snapshot.Contacts[0].GivenName = "Workshop"
			m.pairing.snapshot.Contacts[1].MachineName = "Workshop"
			m.rooms[0].RemoteMembersTotal = 1
			m.rooms[0].RemoteMembersTruncated = truncated

			a := drafted(m, "@worker@Workshop please look")
			problem := strings.ToLower(a.err)
			switch {
			case strings.Contains(problem, "ambiguous"), strings.Contains(problem, "more than one"), strings.Contains(problem, "several"):
			default:
				t.Fatalf("cross-kind collision must report ambiguity: %+v", a)
			}
			if !strings.Contains(problem, "key") {
				t.Fatalf("cross-kind collision must ask for a key before dispatch: %+v", a)
			}
		})
	}
}

func TestMachineAliasesRoomSendsUniqueSecondaryNameByKey(t *testing.T) {
	m := tagModel(worker("home"))
	m.pairing.snapshot.Contacts[0].MachineName = "SignedHome"

	a := sent(t, m, "@worker@SignedHome please look")
	wantMentions(t, a, "worker@"+homeKey)
	if got := m.draftPrefix().body; got != "please look" {
		t.Fatalf("message text changed: %q", got)
	}
}

func TestMachineAliasesRoomFullKeyWinsOverAnotherGuestsName(t *testing.T) {
	m := tagModel(protocol.RoomRemoteMember{Agent: "worker", Contact: studyKey, Workspace: homeKey}, worker("home"))
	m.pairing.snapshot.Contacts[1].LocalName = homeKey

	wantMentions(t, sent(t, m, "@worker@"+homeKey+" please look"), "worker@"+homeKey)
}
