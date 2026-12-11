package main

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAMachineIsPickedByItsNameOrKey(t *testing.T) {
	key := func(start string) string { return "sha256:" + start + strings.Repeat("0", 64-len(start)) }
	people := []protocol.SpacePerson{
		{Workspaces: []protocol.SpaceWorkspace{{Workspace: key("aa11"), Name: "mac-mini", GivenName: "Studio"}, {Workspace: key("aa22"), Name: "laptop"}}},
		{Workspaces: []protocol.SpaceWorkspace{{Workspace: key("bb33"), Name: "Laptop"}}},
	}
	for _, c := range []struct{ choice, want, problem string }{
		{choice: "Studio", want: key("aa11")},
		{choice: "mac-mini", want: key("aa11")},
		{choice: "sha256:bb33", want: key("bb33")},
		{choice: "aa22", want: key("aa22")},
		{choice: key("bb33"), want: key("bb33")},
		{choice: "laptop", problem: "more than one"},
		{choice: "aa1", problem: "no machine"}, // too little of a key
		{choice: "", problem: "no machine"},
	} {
		got, err := machineSelector(c.choice).in(people)
		if got.Workspace != c.want {
			t.Errorf("%q picked %q, want %q", c.choice, got.Workspace, c.want)
		}
		if !refusedFor(err, c.problem) {
			t.Errorf("%q: %v, want %q", c.choice, err, c.problem)
		}
	}
}

func TestNamingNeedsANameOrClear(t *testing.T) {
	for _, c := range []struct {
		words []string
		clear bool
		ok    bool
	}{
		{[]string{"Studio", "Work Mac"}, false, true},
		{[]string{"Studio"}, true, true},
		{[]string{"Studio"}, false, false},
		{[]string{"Studio", " "}, false, false},
		{[]string{"Studio", "Work Mac"}, true, false},
		{[]string{"Studio", "Work", "Mac"}, false, false},
	} {
		if _, _, err := (pairbookArgs{words: c.words, clear: c.clear}).naming(); (err == nil) != c.ok {
			t.Errorf("%v clear=%v: %v", c.words, c.clear, err)
		}
	}
}

// refusedFor: err says problem, or there is neither.
func refusedFor(err error, problem string) bool {
	if err == nil {
		return problem == ""
	}
	return problem != "" && strings.Contains(err.Error(), problem)
}
