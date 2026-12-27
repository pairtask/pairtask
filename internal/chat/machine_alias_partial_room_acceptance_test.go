package chat

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestMachineAliasesPartialContactListKeepsRoomFullKeyAuthoritative(t *testing.T) {
	m := tagModel(protocol.RoomRemoteMember{Agent: "worker", Contact: studyKey, Workspace: homeKey}, worker("home"))
	m.pairing.snapshot.Contacts = m.pairing.snapshot.Contacts[1:]
	m.pairing.snapshot.Contacts[0].LocalName = homeKey
	m.pairing.snapshot.ContactsTruncated = true
	m.pairing.snapshot.ContactsTotal = 2

	wantMentions(t, sent(t, m, "@worker@"+homeKey+" please look"), "worker@"+homeKey)
}

func TestMachineAliasesPartialListsStillRefuseDuplicateRoomLabels(t *testing.T) {
	m := tagModel(worker("Workshop"), protocol.RoomRemoteMember{Agent: "worker", Contact: studyKey, Workspace: "Workshop"})
	m.pairing.snapshot.Contacts = nil
	m.pairing.snapshot.ContactsTruncated = true
	m.pairing.snapshot.ContactsTotal = 2
	m.rooms[0].RemoteMembersTotal = 3
	m.rooms[0].RemoteMembersTruncated = true

	a := drafted(m, "@worker@Workshop please look")
	if !strings.Contains(strings.ToLower(a.err), "key") {
		t.Fatalf("known ambiguous room label must ask for a key before forwarding: %+v", a)
	}
}
