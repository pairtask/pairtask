package view

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The view process answers a fixture's ask with the same detail, then only
// the envelope while nothing changed, and says what it can't read.
func TestServeAnswersAndKnowsWhenNothingChanged(t *testing.T) {
	c := readWindowCase(t, "labels-and-recent")
	ask := func(id int64, since string) string {
		line, err := json.Marshal(Ask{Request: Request{ID: id, View: "peer", Key: c.Key, Local: c.Local, Since: since}, Tools: c.Tools})
		if err != nil {
			t.Fatal(err)
		}
		return string(line) + "\n"
	}
	var first, bad, unknown, again Answer
	serveLines(t, ask(1, "")+"not json\n"+`{"id":3,"view":"peers"}`+"\n", &first, &bad, &unknown)
	checkFirstAnswer(t, first)
	if bad.Error == "" {
		t.Fatalf("invalid JSON went unanswered: %+v", bad)
	}
	if unknown.Error == "" || unknown.ID != 3 {
		t.Fatalf("errors not answered: %+v %+v", bad, unknown)
	}
	serveLines(t, ask(4, first.Rev), &again)
	checkUnchangedAnswer(t, first, again)
}

func serveLines(t *testing.T, input string, answers ...*Answer) {
	t.Helper()
	var out bytes.Buffer
	if err := Serve(strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for _, v := range answers {
		if err := dec.Decode(v); err != nil {
			t.Fatal(err)
		}
	}
}

func checkFirstAnswer(t *testing.T, a Answer) {
	t.Helper()
	if a.ID != 1 || a.Schema != Schema {
		t.Fatalf("first envelope %+v", a)
	}
	if a.Epoch != 2 || a.Rev == "" {
		t.Fatalf("first epoch %d, revision %q", a.Epoch, a.Rev)
	}
	if a.Peer == nil || a.Peer.Title != "Design laptop" {
		t.Fatalf("first answer %+v", a)
	}
}

func checkUnchangedAnswer(t *testing.T, a, again Answer) {
	t.Helper()
	if again.Rev != a.Rev || again.Epoch != 2 {
		t.Fatalf("unchanged envelope %+v", again)
	}
	if !again.Unchanged || again.Peer != nil {
		t.Fatalf("unchanged answer %+v", again)
	}
}

// A view made from the session's retained contact says that contact's
// epoch in its envelope, as its detail does.
func TestServeEnvelopeEpochFromTheRetainedContact(t *testing.T) {
	c := readWindowCase(t, "stale-status")
	if c.Before == nil {
		t.Fatal("need the first status before the failed read")
	}
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	for _, a := range []Ask{
		{Request: Request{ID: 1, View: "peer", Key: c.Key, Local: c.Local}, Tools: c.Before.Tools},
		{Request: Request{ID: 2, View: "peer", Key: c.Key, Local: c.Local}, Tools: c.Tools, Errors: c.Errors},
	} {
		if err := enc.Encode(a); err != nil {
			t.Fatal(err)
		}
	}
	var first, stale Answer
	serveLines(t, in.String(), &first, &stale)
	if stale.Peer == nil || stale.Peer.State != ReadLastKnown {
		t.Fatalf("want retained peer, got %+v", stale.Peer)
	}
	if stale.Epoch != first.Epoch || stale.Epoch == 0 {
		t.Fatalf("stale envelope epoch %d (first %d), state %v", stale.Epoch, first.Epoch, stale.Peer)
	}
}
