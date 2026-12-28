package protocol

import (
	"strings"
	"testing"
	"time"
)

var requestAt = time.Date(2026, 12, 27, 22, 57, 0, 0, time.UTC)

// The sentence is the furthest stage known, and a claim that ended doesn't
// read as being worked on.
func TestRequestSummaryIsTheFurthestStageKnown(t *testing.T) {
	at := requestAt
	seen := func(s PairedRequestStatus) PairedRequestStatus {
		s.Delivery, s.DeliveredAt, s.AcknowledgedAt, s.AcknowledgedBy = "delivered", &at, &at, []string{"reviewer"}
		return s
	}
	claim := func(state string) []Claim {
		return []Claim{{AgentID: "reviewer", Task: "reply", State: state, ClaimedAt: at}}
	}
	for name, c := range map[string]struct {
		status  PairedRequestStatus
		waiting string
		says    string
	}{
		"waiting":            {PairedRequestStatus{Delivery: "queued", QueuedAt: at}, "", "Queued at 27 Dec 22:57 UTC, delivery not confirmed yet. It goes out by itself; don't send it again."},
		"waiting, reason":    {PairedRequestStatus{Delivery: "queued", QueuedAt: at}, "its inbox is full", "Queued at 27 Dec 22:57 UTC, delivery not confirmed yet: its inbox is full."},
		"pairing ended":      {PairedRequestStatus{Delivery: "queued", QueuedAt: at, Link: "ended"}, "", "it won't be: the pairing"},
		"expired":            {PairedRequestStatus{Delivery: "expired"}, "", "Whether it arrived isn't known."},
		"arrived":            {PairedRequestStatus{Delivery: "delivered", DeliveredAt: &at}, "", "Arrived on the other machine at 27 Dec 22:57 UTC. No agent there has acknowledged it, as far as this side was told."},
		"operator":           {PairedRequestStatus{Delivery: "read", DeliveredAt: &at}, "", "Their operator has been shown it."},
		"acknowledged":       {seen(PairedRequestStatus{}), "", "Seen, not answered: reviewer acknowledged it, first at 27 Dec 22:57 UTC."},
		"claimed":            {seen(PairedRequestStatus{Claims: claim(ClaimActive)}), "", "Being worked on: reviewer took reply at 27 Dec 22:57 UTC."},
		"claim released":     {seen(PairedRequestStatus{Claims: claim(ClaimReleased)}), "", "Seen, not answered"},
		"claim done":         {seen(PairedRequestStatus{Claims: claim(ClaimDone)}), "", "Seen, not answered"},
		"review only asked":  {seen(PairedRequestStatus{Review: &RequestReview{"requested", at}}), "", "Seen, not answered"},
		"review accepted":    {seen(PairedRequestStatus{Review: &RequestReview{"accepted", at}}), "", "The review was accepted there, state accepted since 27 Dec 22:57 UTC."},
		"review finished":    {seen(PairedRequestStatus{Review: &RequestReview{"completed", at}, Claims: claim(ClaimActive)}), "", "The review is finished, 27 Dec 22:57 UTC. reviews_asked has the outcome."},
		"review expired":     {seen(PairedRequestStatus{Review: &RequestReview{"review_expired", at}}), "", "The review expired there without a verdict"},
		"answered":           {seen(PairedRequestStatus{ReplyID: "remote:x", Claims: claim(ClaimActive)}), "", "Answered: remote:x"},
		"refused":            {PairedRequestStatus{Delivery: "refused", Refusal: "it needs an update"}, "", "Refused, not delivered: it needs an update"},
		"refused, no reason": {PairedRequestStatus{Delivery: "refused"}, "", "Refused: it was not delivered."},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.status.Summarize(c.waiting); !strings.Contains(got, c.says) {
				t.Fatalf("says %q, want %q", got, c.says)
			}
		})
	}
}
