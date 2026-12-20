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
