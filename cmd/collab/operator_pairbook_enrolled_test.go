package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/pairtask/pairtask/internal/enroll"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #584: with --json a join by organization link says where it ended as
// data, so the Desktop app joining this Mac's sandbox tells "waiting for
// an admin" from "joined" without reading the words.
func TestEnrollAnswerStatesJoinedOrAwaitingAsData(t *testing.T) {
	f := &enroll.Flow{Enroll: protocol.SpaceEnroll{Space: "abcd1234abcd1234abcd1234abcd1234"}, Name: "work-mac"}
	for out, want := range map[enroll.Outcome]string{enroll.Waiting: enrollAwaiting, enroll.Admitted: enrollJoined} {
		answer, err := enrollAnswer(f, out, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := enrolledJSON(t, answer)
		if got.Message == "" {
			t.Fatalf("%s: no message in %+v", out, got)
		}
		if (enrolled{State: got.State, Space: got.Space}) != (enrolled{State: want, Space: f.Enroll.Space}) {
			t.Fatalf("%s: got %+v", out, got)
		}
		if plain := pairbookText(answer, false); plain != got.Message+"\n" {
			t.Fatalf("plain answer = %q, want the message", plain)
		}
	}
}

// enrolledJSON is the answer as --json writes it, parsed.
func enrolledJSON(t *testing.T, answer any) enrolled {
	t.Helper()
	text := pairbookText(answer, true)
	var got enrolled
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("not JSON: %q", text)
	}
	return got
}

// pairbookText is what writePairbook prints for answer; a failing write
// shows up as text that doesn't parse or match.
func pairbookText(answer any, asJSON bool) string {
	var stdout, stderr bytes.Buffer
	if code := writePairbook(answer, asJSON, &stdout, &stderr); code != 0 {
		return "exit " + stderr.String()
	}
	return stdout.String()
}
