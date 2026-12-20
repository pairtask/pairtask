package view

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The header of each parity case: title, other names, status, dot, read
// state and whether it is paired. The full comparison is the parity test.
func TestPeerHeaderMatchesTheWindow(t *testing.T) {
	files, _ := filepath.Glob("../../../testdata/view/peer/*.json")
	if len(files) == 0 {
		t.Skip("no parity fixtures")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			var c struct {
				Key    string          `json:"key"`
				Local  Local           `json:"local"`
				Tools  json.RawMessage `json:"tools"`
				Errors []string        `json:"errors"`
				Want   PeerView        `json:"want"`
				Before *struct {
					Tools json.RawMessage `json:"tools"`
				} `json:"before"`
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &c); err != nil {
				t.Fatal(err)
			}
			in, err := DecodePeerInputs(c.Key, c.Tools, c.Errors)
			if err != nil {
				t.Fatal(err)
			}
			kept := &Session{}
			if c.Before != nil {
				was, err := DecodePeerInputs(c.Key, c.Before.Tools, nil)
				if err != nil {
					t.Fatal(err)
				}
				Peer(was, c.Local, kept)
			}
			got := Peer(in, c.Local, kept)
			check := func(field string, got, want any) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(want)
				if string(g) != string(w) {
					t.Errorf("%s = %s, want %s", field, g, w)
				}
			}
			check("title", got.Title, c.Want.Title)
			check("other_names", got.OtherNames, c.Want.OtherNames)
			check("status", got.Status, c.Want.Status)
			check("dot", got.Dot, c.Want.Dot)
			check("state", got.State, c.Want.State)
			check("paired", got.Paired, c.Want.Paired)
			check("link", got.LinkCard, c.Want.LinkCard)
			want := c.Want.Actions
			if c.Want.State == ReadLastKnown {
				// The documented difference: nothing acts on what was last known.
				for i := range want {
					want[i].Enabled = false
				}
			}
			check("actions", ids(got.Actions), ids(want))
		})
	}
}

// ids are the actions as "id label", with "(off)" when disabled.
func ids(actions []Action) []string {
	out := []string{}
	for _, a := range actions {
		s := a.ID + " " + a.Label
		if !a.Enabled {
			s += " (off)"
		}
		out = append(out, s)
	}
	return out
}
