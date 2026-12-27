package store

import (
	"fmt"
	"reflect"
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

// refusals is a store with sends that were refused, all by "sender".
type refusals struct {
	t *testing.T
	s *Store
}

func newRefusals(t *testing.T) refusals {
	t.Helper()
	s, err := Open(t.TempDir() + "/refusals.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return refusals{t, s}
}

func (r refusals) keep(id string, at time.Time) {
	r.t.Helper()
	err := r.s.KeepSendRefusal(r.t.Context(), SendRefusal{Agent: "sender", MessageID: id, Workspace: "Office", Code: "inbox_full", Reason: "too many", At: at})
	if err != nil {
		r.t.Fatal(err)
	}
}

// read is what the sender reads of its own refused send id.
func (r refusals) read(id string) *protocol.PairedRequestStatus {
	r.t.Helper()
	v, err := r.s.PairedRequestStatus(r.t.Context(), "sender", id)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func (r refusals) found(id string, want bool) {
	r.t.Helper()
	if got := r.read(id) != nil; got != want {
		r.t.Errorf("found %s: %v, want %v", id, got, want)
	}
}

func TestSendRefusalIsReadAsRefusedNeverQueued(t *testing.T) {
	r := newRefusals(t)
	now := time.Now().UTC().Truncate(time.Second)
	r.keep("refused", now)
	want := &protocol.PairedRequestStatus{MessageID: "refused", Workspace: "Office", Delivery: "refused", Refusal: "too many", RefusalCode: "inbox_full", RefusedAt: &now}
	if got := r.read("refused"); !reflect.DeepEqual(got, want) {
		t.Fatalf("reads as %+v, want %+v", got, want)
	}
	other, err := r.s.PairedRequestStatus(t.Context(), "other", "refused")
	if other != nil || err != nil {
		t.Fatalf("another agent reads %+v, %v", other, err)
	}
}

func TestSendRefusalsEndAfterADay(t *testing.T) {
	r := newRefusals(t)
	r.keep("old", time.Now().Add(-refusalKept-time.Minute))
	r.keep("new", time.Now())
	r.found("old", false)
	r.found("new", true)
}

func TestSendRefusalsKeepTheNewestOfAnAgent(t *testing.T) {
	r := newRefusals(t)
	now := time.Now()
	r.keep("first", now)
	for i := range refusalsPerAgent {
		r.keep(fmt.Sprint("later-", i), now.Add(time.Second))
	}
	r.found("first", false)
	r.found("later-0", true)
}
