package view

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// A failed agents_status should keep the last list in this window. A
// successful empty answer replaces it, even if a later read fails.
func TestPeerAgentsRefresh(t *testing.T) {
	before, local := richPeerRead(t)
	s := &Session{}
	live := Peer(before, local, s).Sharing.Rows
	checkLiveShares(t, live)
	failed, _ := richPeerRead(t)
	failed.Agents = nil
	failed.Failed = []string{"agents_status"}
	check := func(want []ShareRow) {
		t.Helper()
		if got := Peer(failed, local, s).Sharing.Rows; !reflect.DeepEqual(got, want) {
			t.Fatalf("failed refresh rendered %+v, want %+v", got, want)
		}
	}
	check(live)
	empty, _ := richPeerRead(t)
	empty.Agents = json.RawMessage(`{"agents":[]}`)
	removed := Peer(empty, local, s).Sharing.Rows
	checkRemovedShare(t, removed, live[0].AgentID)
	check(removed)
	Peer(before, local, s)
	failed.Self.Identity = "sha256:" + strings.Repeat("c", 64)
	check(Peer(failed, local, &Session{}).Sharing.Rows)
}

func checkLiveShares(t *testing.T, live []ShareRow) {
	t.Helper()
	if len(live) != 2 {
		t.Fatalf("want two agents, got %+v", live)
	}
	if live[0].Why != "" || !live[0].On {
		t.Fatalf("expected a shared agent and one other agent: %+v", live)
	}
}

func checkRemovedShare(t *testing.T, removed []ShareRow, id string) {
	t.Helper()
	if len(removed) != 1 {
		t.Fatalf("want one removed agent, got %+v", removed)
	}
	if removed[0].AgentID != id || removed[0].Why != "No longer on this Mac" {
		t.Fatalf("confirmed removal did not replace the previous list: %+v", removed)
	}
}
