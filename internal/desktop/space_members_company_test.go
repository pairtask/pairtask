package desktop

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A company Pairbook space has no invite-link members list (its directory
// answers 404): space_members gives its people instead (the home Mac,
// 2026-12-06).
func TestSpaceMembersReadsACompanySpacesPeople(t *testing.T) {
	people := []protocol.SpacePerson{{Person: "org:01", Name: "Siamion", Workspaces: []protocol.SpaceWorkspace{{Workspace: "sha256:aa", Online: true}}}}
	out, err := membersOrPeople(notFoundMembers, func() (PairbookMembersResult, error) {
		return PairbookMembersResult{People: people, Name: "3t-desktop-test"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.People) != 1 || out.People[0].Name != "Siamion" {
		t.Fatalf("company space's people lost: %+v", out.People)
	}
	if out.Name != "3t-desktop-test" {
		t.Fatalf("space name lost: %q", out.Name)
	}
	data, _ := json.Marshal(out)
	if !strings.Contains(string(data), `"status_known":false`) || !strings.Contains(string(data), `"members":[]`) {
		t.Fatalf("an unknown status or the members list is missing from the answer: %s", data)
	}
}

func TestSpaceMembersKeepsInviteLinkMembers(t *testing.T) {
	asked := false
	out, err := membersOrPeople(
		func() ([]protocol.SpaceMember, error) {
			return []protocol.SpaceMember{{Node: "sha256:bb", Name: "Alice"}}, nil
		},
		func() (PairbookMembersResult, error) { asked = true; return PairbookMembersResult{}, nil })
	if err != nil || len(out.Members) != 1 {
		t.Fatalf("invite-link members: %+v, %v", out, err)
	}
	if asked {
		t.Fatal("an invite-link space's members also asked for a company space's people")
	}
	data, _ := json.Marshal(out)
	if strings.Contains(string(data), "status_known") || strings.Contains(string(data), "people") {
		t.Fatalf("an invite-link answer carries company fields: %s", data)
	}
}

func TestSpaceMembersErrorSaysWhatToDo(t *testing.T) {
	_, err := membersOrPeople(notFoundMembers, func() (PairbookMembersResult, error) {
		return PairbookMembersResult{}, errors.New("space x is not pinned here")
	})
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"404", "not pinned", "pairbook_spaces"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
}

func notFoundMembers() ([]protocol.SpaceMember, error) {
	return nil, errors.New("space: directory answered 404 not_found")
}
