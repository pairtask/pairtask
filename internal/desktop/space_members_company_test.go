package desktop

import (
	"errors"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A company Pairbook space has no invite-link members list (its directory
// answers 404): space_members gives its people instead (the home Mac,
// 2026-12-06).
func TestSpaceMembersReadsACompanySpacesPeople(t *testing.T) {
	notFound := errors.New("space: directory answered 404 not_found")
	people := []protocol.SpacePerson{{Person: "org:01", Name: "Siamion", Workspaces: []protocol.SpaceWorkspace{{Workspace: "sha256:aa", Online: true}}}}
	out, err := membersOrPeople(
		func() ([]protocol.SpaceMember, error) { return nil, notFound },
		func() (PairbookMembersResult, error) {
			return PairbookMembersResult{People: people, StatusKnown: true, Name: "3t-desktop-test"}, nil
		})
	if err != nil || len(out.People) != 1 || out.People[0].Name != "Siamion" || !out.StatusKnown || out.Name != "3t-desktop-test" || out.Members == nil {
		t.Fatalf("company space's people lost: %+v, %v", out, err)
	}
}

func TestSpaceMembersKeepsInviteLinkMembers(t *testing.T) {
	asked := false
	out, err := membersOrPeople(
		func() ([]protocol.SpaceMember, error) {
			return []protocol.SpaceMember{{Node: "sha256:bb", Name: "Alice"}}, nil
		},
		func() (PairbookMembersResult, error) { asked = true; return PairbookMembersResult{}, nil })
	if err != nil || len(out.Members) != 1 || asked || out.People != nil {
		t.Fatalf("invite-link members: %+v, %v, people asked %v", out, err, asked)
	}
}

func TestSpaceMembersErrorSaysWhatToDo(t *testing.T) {
	_, err := membersOrPeople(
		func() ([]protocol.SpaceMember, error) {
			return nil, errors.New("space: directory answered 404 not_found")
		},
		func() (PairbookMembersResult, error) {
			return PairbookMembersResult{}, errors.New("space x is not pinned here")
		})
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "not pinned") || !strings.Contains(err.Error(), "pairbook_spaces") {
		t.Fatalf("error without both causes and a next step: %v", err)
	}
}
