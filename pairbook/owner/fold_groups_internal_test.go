package owner

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/pairbook"
)

// Copying groups keeps their org members (company-account people), both
// when a policy is set and when a batch builds the next map: a copy that
// kept only key members dropped them on every save (the operator's test,
// 2026-12-04). A copy shares no slice with the original.
func TestGroupCopiesKeepOrgMembers(t *testing.T) {
	group := pairbook.Group{Name: "3t-work", Members: []pairbook.Lineage{{1}}, OrgMembers: []pairbook.PersonID{{2}, {3}}}
	for name, got := range map[string]pairbook.Group{
		"cloneGroups": cloneGroups([]pairbook.Group{group})[0],
		"newWorking":  newWorking(pairbook.SpaceMap{Groups: []pairbook.Group{group}}).sm.Groups[0],
	} {
		if !sameGroup(got, group) {
			t.Fatalf("%s: %+v, want %+v", name, got, group)
		}
		got.OrgMembers[0] = pairbook.PersonID{9}
		if group.OrgMembers[0] != (pairbook.PersonID{2}) {
			t.Fatalf("%s: the copy shares its org members with the original", name)
		}
	}
}

func sameGroup(a, b pairbook.Group) bool {
	return a.Name == b.Name && slices.Equal(a.Members, b.Members) && slices.Equal(a.OrgMembers, b.OrgMembers)
}
