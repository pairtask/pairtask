package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// statsBroker counts any range but 30 days, which takes it too long.
func statsBroker(t *testing.T) *operatorStub {
	return newOperatorStub(t, func(m protocol.Message) protocol.Message {
		if m.StatsRequest.Days == 30 {
			return protocol.Message{Type: protocol.TypeError, MessageID: m.MessageID, Code: protocol.ErrStatsTimeout, Detail: "stats took too long to count"}
		}
		return protocol.Message{Type: protocol.TypeOperatorStatsResult, MessageID: m.MessageID, Stats: &protocol.Stats{Days: m.StatsRequest.Days, Accepted: 312}}
	})
}

// askStats runs the command as the app does: its answer as printed, and
// whether it failed.
func askStats(t *testing.T, s *operatorStub, request string) (string, bool) {
	t.Helper()
	var out bytes.Buffer
	err := runStats([]string{"--dir", s.dir}, strings.NewReader(request), &out, io.Discard)
	var answer statsAnswer
	if json.Unmarshal(out.Bytes(), &answer) != nil {
		t.Fatalf("%s: answered %q", request, out.String())
	}
	if answer.Stats != nil {
		return fmt.Sprintf("%d days, %d accepted", answer.Stats.Days, answer.Stats.Accepted), err != nil
	}
	return strings.TrimSpace(answer.Code + ": " + answer.Error), err != nil
}

func TestStatsAsksTheBrokerAsTheOperator(t *testing.T) {
	s := statsBroker(t)
	answer, failed := askStats(t, s, `{"days":7,"routes":200}`)
	if failed || answer != "7 days, 312 accepted" {
		t.Fatalf("answered %q, failed %v", answer, failed)
	}
	m := <-s.seen
	if m.Type != protocol.TypeOperatorStats || *m.StatsRequest != (protocol.StatsRequest{Days: 7, Routes: 200}) {
		t.Fatalf("sent %+v", m)
	}
}

func TestStatsSaysWhenCountingTookTooLong(t *testing.T) {
	answer, failed := askStats(t, statsBroker(t), `{"days":30}`)
	if !failed || !strings.HasPrefix(answer, protocol.ErrStatsTimeout+": ") {
		t.Fatalf("answered %q, failed %v", answer, failed)
	}
}

func TestStatsRefusesABadRequestItself(t *testing.T) {
	s := statsBroker(t)
	for _, refused := range []string{`{"days":2}`, `{"routes":201}`, `{"days":1,"contact":"x"}`, `nonsense`} {
		if answer, failed := askStats(t, s, refused); !failed || answer == ":" {
			t.Errorf("%s: answered %q, failed %v", refused, answer, failed)
		}
	}
	if len(s.seen) != 0 {
		t.Error("a refused request reached the broker")
	}
}
