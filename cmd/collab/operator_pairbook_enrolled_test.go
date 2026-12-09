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
	for _, tc := range []struct {
		out  enroll.Outcome
		want string
	}{{enroll.Waiting, enrollAwaiting}, {enroll.Admitted, enrollJoined}} {
		answer, err := enrollAnswer(f, tc.out, nil)
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if code := writePairbook(answer, true, &stdout, &stderr); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		var got enrolled
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatalf("not JSON: %q", stdout.String())
		}
		if got.State != tc.want || got.Space != f.Enroll.Space || got.Message == "" {
			t.Fatalf("%s: got %+v", tc.out, got)
		}
		stdout.Reset()
		writePairbook(answer, false, &stdout, &stderr)
		if stdout.String() != got.Message+"\n" {
			t.Fatalf("plain answer = %q, want the message", stdout.String())
		}
	}
}
