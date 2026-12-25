package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestStatsOperatorBoundary(t *testing.T) {
	s := newOperatorStub(t, func(m protocol.Message) protocol.Message {
		if m.StatsRequest.Days == 30 {
			return protocol.Message{Type: protocol.TypeError, MessageID: m.MessageID, Code: protocol.ErrStatsTimeout, Detail: "stats took too long to count"}
		}
		return protocol.Message{Type: protocol.TypeOperatorStatsResult, MessageID: m.MessageID, Stats: &protocol.Stats{Days: m.StatsRequest.Days, Accepted: 312}}
	})
	ask := func(request string) (statsAnswer, error) {
		t.Helper()
		var out bytes.Buffer
		err := runStats([]string{"--dir", s.dir}, strings.NewReader(request), &out, io.Discard)
		var answer statsAnswer
		if json.Unmarshal(out.Bytes(), &answer) != nil {
			t.Fatalf("%s: answered %q", request, out.String())
		}
		return answer, err
	}
	answer, err := ask(`{"days":7,"routes":200}`)
	if m := <-s.seen; err != nil || m.Type != protocol.TypeOperatorStats || *m.StatsRequest != (protocol.StatsRequest{Days: 7, Routes: 200}) {
		t.Fatalf("sent %+v, %v", m, err)
	}
	if answer.Stats == nil || answer.Stats.Days != 7 || answer.Stats.Accepted != 312 {
		t.Fatalf("answered %+v", answer)
	}
	answer, err = ask(`{"days":30}`)
	<-s.seen
	if err == nil || answer.Code != protocol.ErrStatsTimeout || answer.Stats != nil {
		t.Fatalf("a count that took too long: %+v, %v", answer, err)
	}
	for _, refused := range []string{`{"days":2}`, `{"routes":201}`, `{"days":1,"contact":"x"}`, `nonsense`} {
		if answer, err := ask(refused); err == nil || answer.Error == "" {
			t.Errorf("%s: %+v, %v", refused, answer, err)
		}
	}
	if len(s.seen) != 0 {
		t.Error("a refused request reached the broker")
	}
}
