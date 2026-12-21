package view

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// The header of each parity case: title, other names, status, dot, read
// state and whether it is paired. The full comparison is the parity test.
func TestPeerHeaderMatchesTheWindow(t *testing.T) {
	files, err := filepath.Glob("../../../testdata/view/peer/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip("no parity fixtures")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			got, want := readHeaderViews(t, file)
			checkHeader(t, got, want)
		})
	}
}

func readHeaderViews(t *testing.T, file string) (PeerView, PeerView) {
	t.Helper()
	var c struct {
		windowRead
		Want   PeerView    `json:"want"`
		Before *windowRead `json:"before"`
	}
	loadWindowFixture(t, file, &c)
	in := c.inputs(t)
	kept := &Session{}
	if c.Before != nil {
		was := windowRead{Key: c.Key, Tools: c.Before.Tools, Local: c.Local}
		was.render(t, kept)
	}
	return Peer(in, c.Local, kept), c.Want
}

func checkHeader(t *testing.T, got, want PeerView) {
	t.Helper()
	check := func(field string, got, want any) {
		t.Helper()
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		if string(g) != string(w) {
			t.Errorf("%s = %s, want %s", field, g, w)
		}
	}
	check("title", got.Title, want.Title)
	check("other_names", got.OtherNames, want.OtherNames)
	check("status", got.Status, want.Status)
	check("dot", got.Dot, want.Dot)
	check("state", got.State, want.State)
	check("paired", got.Paired, want.Paired)
	check("link", got.LinkCard, want.LinkCard)
	if want.State == ReadLastKnown {
		// The preview disables controls when it only has the last known state.
		for i := range want.Actions {
			want.Actions[i].Enabled = false
		}
	}
	check("actions", ids(got.Actions), ids(want.Actions))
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
