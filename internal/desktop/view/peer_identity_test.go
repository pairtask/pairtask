package view

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// A workspace change can leave the same contact and numeric epoch in
// pair_status. No detail from this window's old identity may fill a gap.
func TestServePairStatusIdentity(t *testing.T) {
	t.Run("whoami-unavailable", func(t *testing.T) { checkWorkspaceSwitch(t, false) })
	t.Run("conflicting-reads", func(t *testing.T) { checkWorkspaceSwitch(t, true) })
}

func checkWorkspaceSwitch(t *testing.T, conflict bool) {
	t.Helper()
	c := readWindowCase(t, "labels-and-recent")
	s := &Session{}
	first := c.windowRead.ask(t, s)
	if first.Peer == nil {
		t.Fatal("need a peer before switching workspaces")
	}
	if len(first.Peer.Overview.Recent) == 0 || len(first.Peer.Trust.Rows) == 0 {
		t.Fatal("need a first read with history and trust")
	}
	next := c.windowRead
	next.Tools, next.Errors = changedWorkspace(t, c.Tools, conflict)
	want := next.ask(t, &Session{})
	got := next.ask(t, s)
	if conflict && got.Error != "" {
		// The window can retry conflicting reads from scratch.
		if got.Peer != nil || got.Unchanged {
			t.Fatal("a conflict must not supply or retain a peer")
		}
		return
	}
	checkNewIdentity(t, first, want, got)
}

func (read windowRead) ask(t *testing.T, session *Session) Answer {
	t.Helper()
	line, err := json.Marshal(Ask{Request: Request{ID: 1, View: "peer", Key: read.Key, Local: read.Local}, Tools: read.Tools, Errors: read.Errors})
	if err != nil {
		t.Fatal(err)
	}
	return answer(line, session)
}

func checkNewIdentity(t *testing.T, first, want, got Answer) {
	t.Helper()
	if got.Error != "" || got.Peer == nil {
		t.Fatalf("expected a fresh answer, got %+v", got)
	}
	if got.Epoch != first.Epoch || !reflect.DeepEqual(got.Peer, want.Peer) {
		t.Fatal("a different pair_status identity with the same peer and epoch must start fresh")
	}
}

func changedWorkspace(t *testing.T, data json.RawMessage, conflict bool) (json.RawMessage, []string) {
	t.Helper()
	var reads map[string]any
	if err := json.Unmarshal(data, &reads); err != nil {
		t.Fatal(err)
	}
	status, ok := reads["pair_status"].(map[string]any)
	if !ok {
		t.Fatal("missing pair_status")
	}
	status["identity"] = "sha256:" + strings.Repeat("9", 64)
	failed := []string{"check_inbox", "person_keys", "agents_status", "files", "rooms"}
	if !conflict {
		failed = append(failed, "whoami")
	}
	for _, key := range failed {
		delete(reads, key)
	}
	changed, err := json.Marshal(reads)
	if err != nil {
		t.Fatal(err)
	}
	return changed, failed
}
