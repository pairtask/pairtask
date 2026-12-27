package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Every state a review request can end in has its own words, so a finished
// one never reads as seen and not answered.
func TestEveryFinalReviewStateHasWords(t *testing.T) {
	for state := range askFinal {
		got := protocol.PairedRequestStatus{Delivery: "delivered", Review: &protocol.RequestReview{State: state, At: time.Now()}}.Summarize("")
		if !strings.Contains(got, "reviews_asked has the outcome") {
			t.Errorf("%s says %q", state, got)
		}
	}
}

// Refusals are kept for a day and at most refusalsPerAgent for an agent,
// and nobody else reads them.
func TestSendRefusalsAreBoundedAndTheSendersOwn(t *testing.T) {
	s, err := Open(t.TempDir() + "/refusals.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now()
	keep := func(id string, at time.Time) {
		t.Helper()
		if err := s.KeepSendRefusal(t.Context(), SendRefusal{Agent: "sender", MessageID: id, Workspace: "Office", Code: "inbox_full", Reason: "too many", At: at}); err != nil {
			t.Fatal(err)
		}
	}
	found := func(agent, id string) *protocol.PairedRequestStatus {
		t.Helper()
		v, err := s.PairedRequestStatus(t.Context(), agent, id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	keep("old", now.Add(-refusalKept-time.Minute))
	keep("kept", now)
	v := found("sender", "kept")
	if v == nil || v.Delivery != "refused" || v.RefusalCode != "inbox_full" || v.RefusedAt == nil || !v.QueuedAt.IsZero() {
		t.Fatalf("a kept refusal reads as %+v", v)
	}
	if found("sender", "old") != nil || found("other", "kept") != nil {
		t.Fatal("an old refusal, or another agent's, was found")
	}
	for i := range refusalsPerAgent {
		keep(fmt.Sprint("later-", i), now.Add(time.Second))
	}
	if found("sender", "kept") != nil || found("sender", "later-0") == nil {
		t.Fatal("the bound should drop the oldest refusal and keep the newer ones")
	}
}
