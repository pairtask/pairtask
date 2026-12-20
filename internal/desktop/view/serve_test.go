package view

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The view process answers a fixture's ask with the same detail, then only
// the envelope while nothing changed, and says what it can't read.
func TestServeAnswersAndKnowsWhenNothingChanged(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/view/peer/labels-and-recent.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Key   string          `json:"key"`
		Local Local           `json:"local"`
		Tools json.RawMessage `json:"tools"`
		Want  json.RawMessage `json:"want"`
	}
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	ask := func(id int64, since string) string {
		line, _ := json.Marshal(Ask{Request: Request{ID: id, View: "peer", Key: c.Key, Local: c.Local, Since: since}, Tools: c.Tools})
		return string(line) + "\n"
	}
	var out bytes.Buffer
	first := ask(1, "")
	if err := Serve(strings.NewReader(first+"not json\n"+`{"id":3,"view":"peers"}`+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var a, bad, unknown Answer
	for _, v := range []*Answer{&a, &bad, &unknown} {
		if err := dec.Decode(v); err != nil {
			t.Fatal(err)
		}
	}
	if a.ID != 1 || a.Schema != Schema || a.Epoch != 2 || a.Rev == "" || a.Peer == nil || a.Peer.Title != "Design laptop" {
		t.Fatalf("first answer %+v", a)
	}
	if bad.Error == "" || unknown.Error == "" || unknown.ID != 3 {
		t.Fatalf("errors not answered: %+v %+v", bad, unknown)
	}
	out.Reset()
	if err := Serve(strings.NewReader(ask(4, a.Rev)), &out); err != nil {
		t.Fatal(err)
	}
	var again Answer
	if err := json.NewDecoder(&out).Decode(&again); err != nil {
		t.Fatal(err)
	}
	if !again.Unchanged || again.Peer != nil || again.Rev != a.Rev || again.Epoch != 2 {
		t.Fatalf("unchanged answer %+v", again)
	}
}

// A view made from the session's retained contact says that contact's
// epoch in its envelope, as its detail does.
func TestServeEnvelopeEpochFromTheRetainedContact(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/view/peer/stale-status.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Key    string          `json:"key"`
		Local  Local           `json:"local"`
		Tools  json.RawMessage `json:"tools"`
		Errors []string        `json:"errors"`
		Before struct {
			Tools json.RawMessage `json:"tools"`
		} `json:"before"`
	}
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	var in strings.Builder
	for i, a := range []Ask{
		{Request: Request{ID: 1, View: "peer", Key: c.Key, Local: c.Local}, Tools: c.Before.Tools},
		{Request: Request{ID: 2, View: "peer", Key: c.Key, Local: c.Local}, Tools: c.Tools, Errors: c.Errors},
	} {
		line, _ := json.Marshal(a)
		in.Write(line)
		in.WriteString("\n")
		_ = i
	}
	var out bytes.Buffer
	if err := Serve(strings.NewReader(in.String()), &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var first, stale Answer
	if err := dec.Decode(&first); err != nil {
		t.Fatal(err)
	}
	if err := dec.Decode(&stale); err != nil {
		t.Fatal(err)
	}
	if stale.Peer == nil || stale.Peer.State != ReadLastKnown || stale.Epoch != first.Epoch || stale.Epoch == 0 {
		t.Fatalf("stale envelope epoch %d (first %d), state %v", stale.Epoch, first.Epoch, stale.Peer)
	}
}
