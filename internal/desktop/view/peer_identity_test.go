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
	for _, conflict := range []bool{false, true} {
		name := "whoami-unavailable"
		if conflict {
			name = "conflicting-reads"
		}
		t.Run(name, func(t *testing.T) {
			c := readWindowCase(t, "labels-and-recent")
			s := &Session{}
			ask := func(tools json.RawMessage, failed []string, session *Session) Answer {
				t.Helper()
				line, err := json.Marshal(Ask{Request: Request{ID: 1, View: "peer", Key: c.Key, Local: c.Local}, Tools: tools, Errors: failed})
				if err != nil {
					t.Fatal(err)
				}
				return answer(line, session)
			}
			first := ask(c.Tools, nil, s)
			if first.Peer == nil || len(first.Peer.Overview.Recent) == 0 || len(first.Peer.Trust.Rows) == 0 {
				t.Fatal("need a first read with history and trust")
			}
			changed, failed := changedWorkspace(t, c.Tools, conflict)
			want := ask(changed, failed, &Session{})
			got := ask(changed, failed, s)
			if got.Error != "" && conflict && got.Peer == nil && !got.Unchanged {
				return // the window can retry conflicting reads from scratch
			}
			if got.Error != "" || got.Peer == nil || got.Epoch != first.Epoch || !reflect.DeepEqual(got.Peer, want.Peer) {
				t.Fatal("a different pair_status identity with the same peer and epoch must start fresh")
			}
		})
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
