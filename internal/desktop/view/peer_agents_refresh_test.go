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
	if len(live) != 2 || live[0].Why != "" || !live[0].On {
		t.Fatalf("expected a shared agent and one other agent: %+v", live)
	}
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
	if len(removed) != 1 || removed[0].AgentID != live[0].AgentID || removed[0].Why != "No longer on this Mac" {
		t.Fatalf("confirmed removal did not replace the previous list: %+v", removed)
	}
	check(removed)
	Peer(before, local, s)
	failed.Self.Identity = "sha256:" + strings.Repeat("c", 64)
	check(Peer(failed, local, &Session{}).Sharing.Rows)
}
