package view

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// The space is still listed. Its roster failed independently of the
// space list, and the directory may itself be old (Desktop link-state.js).
func rosterRead(t *testing.T, failed, fresh bool) (PeerInputs, Local) {
	t.Helper()
	c := readWindowCase(t, "literal-agent-ids")
	var tools map[string]json.RawMessage
	if err := json.Unmarshal(c.Tools, &tools); err != nil {
		t.Fatal(err)
	}
	var errors []string
	if failed {
		delete(tools, "pairbook_members")
		errors = []string{"pairbook_members"}
	}
	data, err := json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	in, err := DecodePeerInputs(c.Key, data, errors)
	if err != nil {
		t.Fatal(err)
	}
	if in.Inbox == nil || len(in.Book.Spaces) != 1 {
		t.Fatal("need one directory and one team space")
	}
	in.Inbox.Fresh = fresh
	return in, c.Local
}

func TestPeerFailedMembersDoesNotConfirmSharing(t *testing.T) {
	s := &Session{}
	before, local := rosterRead(t, false, false)
	live := Peer(before, local, s)
	if len(live.Overview.Agents) != 3 {
		t.Fatal("need the three team agents")
	}
	for i := 0; i < 2; i++ {
		failed, _ := rosterRead(t, true, false)
		got := Peer(failed, local, s).Overview
		checkUnconfirmedTeam(t, i, got, live.Overview.Agents)
	}
	fresh, _ := rosterRead(t, true, true)
	checkFreshHelper(t, Peer(fresh, local, s).Overview.Agents)
}

func checkUnconfirmedTeam(t *testing.T, i int, got Overview, live []Agent) {
	t.Helper()
	if got.AgentsHead != "Their agents" || len(got.Agents) != len(live) {
		t.Fatalf("read %d lost the unconfirmed team roster: %+v", i, got.Agents)
	}
	for n, a := range got.Agents {
		checkUnconfirmedAgent(t, i, a, live[n].ID)
	}
}

func checkUnconfirmedAgent(t *testing.T, i int, a Agent, id string) {
	t.Helper()
	if a.Reachable || a.ID != id {
		t.Errorf("read %d should show unreachable agent %q: %+v", i, id, a)
	}
	if a.Copy != "" || a.CopyLabel != "" {
		t.Errorf("read %d allowed copying an unconfirmed agent: %+v", i, a)
	}
	if a.Why != "Sharing unconfirmed since the team space last updated" {
		t.Errorf("read %d gave the wrong tile: %+v", i, a)
	}
}

func checkFreshHelper(t *testing.T, agents []Agent) {
	t.Helper()
	if len(agents) != 1 || agents[0].ID != "helper" {
		t.Fatalf("a fresh directory should supersede the retained roster: %+v", agents)
	}
	if !agents[0].Reachable || agents[0].Copy != "@helper" {
		t.Fatalf("want a reachable helper with a copy action, got %+v", agents[0])
	}
}

func TestPeerRosterIsForgotten(t *testing.T) {
	for _, why := range []string{"left", "empty", "identity"} {
		t.Run(why, func(t *testing.T) {
			s := &Session{}
			before, local := rosterRead(t, false, false)
			Peer(before, local, s)
			next, _ := rosterRead(t, false, false)
			fail, _ := rosterRead(t, true, false)
			switch why {
			case "left":
				next.Book = Book{}
			case "empty":
				next.Book.Members[next.Book.Spaces[0].Space] = json.RawMessage(`{"people":[]}`)
			case "identity":
				fail.Self.Identity = "sha256:" + strings.Repeat("c", 64)
			}
			Peer(next, local, s)
			got := Peer(fail, local, s).Overview
			want := Peer(fail, local, &Session{}).Overview
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("resurrected a previous roster after %s: %+v", why, got.Agents)
			}
		})
	}
}

// A program warning stays visible from the first decision through saving.
// It is a display change even if the name, size and offer ID are identical.
func TestPeerProgramWarning(t *testing.T) {
	for _, state := range []string{"awaiting_approval", "verified"} {
		t.Run(state, func(t *testing.T) {
			in, local := richPeerRead(t)
			plain := incomingOfferView(t, in, local, incomingOffer{state, false})
			program := incomingOfferView(t, in, local, incomingOffer{state, true})
			if hasProgramWarning(t, plain) || !hasProgramWarning(t, program) {
				t.Fatalf("program warning missing or misplaced: %+v", program.Files.Rows)
			}
			epoch := in.Contact.PairingEpoch
			if Rev(in.Key, epoch, plain) == Rev(in.Key, epoch, program) {
				t.Fatal("program warning did not invalidate the view")
			}
		})
	}
}

type incomingOffer struct {
	state      string
	executable bool
}

func incomingOfferView(t *testing.T, in PeerInputs, local Local, offer incomingOffer) PeerView {
	t.Helper()
	var files map[string][]map[string]any
	if err := json.Unmarshal(in.Files, &files); err != nil {
		t.Fatal(err)
	}
	if len(files["incoming"]) != 1 {
		t.Fatal("need a single incoming offer")
	}
	row := files["incoming"][0]
	row["state"] = offer.state
	row["exec"] = offer.executable
	raw, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	in.Files = raw
	return Peer(in, local, &Session{})
}

func hasProgramWarning(t *testing.T, v PeerView) bool {
	t.Helper()
	if len(v.Files.Rows) != 1 {
		t.Fatal("expected one incoming file")
	}
	raw, err := json.Marshal(v.Files.Rows[0])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), "a program: opening it runs it")
}
