package view

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Desktop model.js addMachines/keepLast: a live roster beats a remembered
// one. Among live rosters the last one listing this workspace supplies its
// agents. A successful answer with no such machine leaves the first alone.
func TestPeerTwoSpaceRosters(t *testing.T) {
	before, local := rosterRead(t, false, false)
	first := before.Book.Spaces[0]
	second := Space{Space: strings.Repeat("f", 32), Name: "Second"}
	live := func(name, reach, why string) json.RawMessage {
		const result = `{"status_known":true,"people":[{"name":"Sam","workspaces":[
			{"workspace":%q,"name":"Studio","online":true,"agents":[{"name":%q,"reach":%q,"why":%q}]}]}]}`
		return json.RawMessage(fmt.Sprintf(result, before.Key, name, reach, why))
	}
	empty := json.RawMessage(`{"people":[]}`)
	earlier, current := live("earlier", "yes", ""), live("current", "yes", "")
	refusal := live("earlier", "no", "not_shared")
	before.Book.Spaces = []Space{first, second}
	before.Book.Members = map[string]json.RawMessage{first.Space: earlier, second.Space: empty}
	for _, tc := range []spaceRosterCase{
		{"stale-first", nil, current, false, "current", true},
		{"stale-last", nil, current, true, "current", true},
		{"both-list", earlier, current, false, "current", true},
		{"second-refuses", earlier, refusal, false, "earlier", false},
		{"first-refuses", refusal, earlier, false, "earlier", true},
		{"empty-second", earlier, empty, false, "earlier", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Session{}
			Peer(before, local, s)
			next := tc.refresh(before)
			tc.check(t, Peer(next, local, s).Overview.Agents)
		})
	}
}

type spaceRosterCase struct {
	name      string
	a, b      json.RawMessage
	reverse   bool
	id        string
	reachable bool
}

func (tc spaceRosterCase) refresh(next PeerInputs) PeerInputs {
	first, second := next.Book.Spaces[0], next.Book.Spaces[1]
	if tc.reverse {
		next.Book.Spaces = []Space{second, first}
	}
	next.Book.Members = map[string]json.RawMessage{second.Space: tc.b}
	if tc.a != nil {
		next.Book.Members[first.Space] = tc.a
	}
	return next
}

func (tc spaceRosterCase) check(t *testing.T, got []Agent) {
	t.Helper()
	if len(got) != 1 || got[0].ID != tc.id {
		t.Fatalf("want a single agent %q, got %+v", tc.id, got)
	}
	if got[0].Reachable != tc.reachable || (got[0].Copy != "") != tc.reachable {
		t.Fatalf("want agent %q reachable %t, got %+v", tc.id, tc.reachable, got)
	}
	if !tc.reachable && got[0].Why != "Not shared with this machine" {
		t.Fatalf("wrong reason for the disabled tile: %q", got[0].Why)
	}
}
