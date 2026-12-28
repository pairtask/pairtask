package protocol

import (
	"slices"
	"strings"
	"time"
)

// Summarize is where a message to a paired workspace stands, in one
// sentence, by the furthest stage known. waiting is why it may not have
// left yet, "" when that isn't known. The other machine can hold a queued
// message already, its receipt still on the way. It names no address, key
// or text.
func (s PairedRequestStatus) Summarize(waiting string) string {
	for _, stage := range []func() string{s.refusedStage, s.reviewEndedStage, s.answeredStage, s.workedOnStage, s.acknowledgedStage, s.arrivedStage} {
		if line := stage(); line != "" {
			return line
		}
	}
	return s.waitingStage(waiting)
}

func (s PairedRequestStatus) refusedStage() string {
	if s.Delivery != "refused" {
		return ""
	}
	if s.Refusal == "" {
		return "Refused: it was not delivered."
	}
	return "Refused, not delivered: " + s.Refusal
}

// endedReviews are the review states nothing more comes after, in words.
var endedReviews = map[string]string{
	"completed":       "The review is finished",
	"published":       "The review is finished and published",
	"declined":        "The review was declined there",
	"cancelled":       "The review request was cancelled",
	"stale":           "The review ended because the change moved",
	"expired":         "The review request expired before anyone there took it",
	"review_expired":  "The review expired there without a verdict",
	"withheld":        "The review request was not passed on there",
	"refused":         "The review request was refused there",
	"unsent":          "The review request was never sent",
	"contact_removed": "The review request ended with the pairing",
}

func (s PairedRequestStatus) reviewEndedStage() string {
	if s.Review == nil || endedReviews[s.Review.State] == "" {
		return ""
	}
	return endedReviews[s.Review.State] + ", " + utcMinute(s.Review.At) + ". reviews_asked has the outcome."
}

func (s PairedRequestStatus) answeredStage() string {
	if s.ReplyID == "" {
		return ""
	}
	return "Answered: " + s.ReplyID
}

// workingStates are the review states in which someone there has it in hand.
var workingStates = []string{"accepted", "submitted", "publishing"}

func (s PairedRequestStatus) workedOnStage() string {
	if s.Review != nil && slices.Contains(workingStates, s.Review.State) {
		return "The review was accepted there, state " + s.Review.State + " since " + utcMinute(s.Review.At) + "."
	}
	i := slices.IndexFunc(s.Claims, func(c Claim) bool { return c.State == ClaimActive })
	if i < 0 {
		return ""
	}
	return "Being worked on: " + s.Claims[i].AgentID + " took " + s.Claims[i].Task + " at " + utcMinute(s.Claims[i].ClaimedAt) + "."
}

func (s PairedRequestStatus) acknowledgedStage() string {
	if s.AcknowledgedAt == nil {
		return ""
	}
	return "Seen, not answered: " + strings.Join(s.AcknowledgedBy, ", ") + " acknowledged it, first at " + utcMinute(*s.AcknowledgedAt) + "."
}

func (s PairedRequestStatus) arrivedStage() string {
	switch {
	case s.Delivery == "read":
		return "Their operator has been shown it. No answer yet."
	case s.DeliveredAt != nil:
		return "Arrived on the other machine at " + utcMinute(*s.DeliveredAt) + ". No agent there has acknowledged it, as far as this side was told. Don't send it again."
	}
	return ""
}

func (s PairedRequestStatus) waitingStage(waiting string) string {
	switch {
	case s.Delivery == "expired":
		return "No longer offered. Whether it arrived isn't known."
	case s.Link == "ended":
		return "Not delivered as far as is known, and it won't be: the pairing it was sent under has ended."
	}
	line := "Queued at " + utcMinute(s.QueuedAt) + ", delivery not confirmed yet"
	if waiting != "" {
		line += ": " + waiting
	}
	return line + ". It goes out by itself; don't send it again."
}

func utcMinute(t time.Time) string { return t.UTC().Format("2 Jan 15:04 UTC") }
