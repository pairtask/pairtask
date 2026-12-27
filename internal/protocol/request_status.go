package protocol

import "time"

const (
	RequestStatusVersion   = 34
	RequestDeadlineVersion = 35
	// RemoteLeaveVersion: room_leave with workspace leaves that paired
	// workspace's room, never a local one by the same name (#643).
	RemoteLeaveVersion      = 36
	TypeRequestStatusGet    = "request_status_get"
	TypeRequestStatusResult = "request_status_result"
)

// PairedRequestStatus describes the caller's own outbound message. Delivery
// is the peer broker's receipt. ReplyID names the first reply correlated on import.
//
// What follows FailingSince came later and is absent when unknown: an older
// broker here, or a workspace there that reports none of it. A missing
// acknowledgment therefore never proves that nobody has seen the message.
type PairedRequestStatus struct {
	MessageID    string     `json:"message_id"`
	Workspace    string     `json:"workspace"`
	Delivery     string     `json:"delivery"`
	ExpectedBy   *time.Time `json:"expected_by,omitempty"`
	QueuedAt     time.Time  `json:"queued_at,omitzero"`
	DeliveredAt  *time.Time `json:"delivered_at,omitempty"`
	ReplyID      string     `json:"reply_id,omitempty"`
	Refusal      string     `json:"refusal,omitempty"`
	Link         string     `json:"link,omitempty"`
	FailingSince *time.Time `json:"failing_since,omitempty"`
	// RefusedAt and RefusalCode are of a send this broker refused, which was
	// never queued: it has no queued_at, and Refusal says why in words.
	RefusedAt   *time.Time `json:"refused_at,omitempty"`
	RefusalCode string     `json:"refusal_code,omitempty"`
	// AcknowledgedBy are the agents there that acknowledged the message,
	// first to last, AcknowledgedAt when the first one did. It means they
	// have seen it, not that they agree or will do it.
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
	AcknowledgedBy []string   `json:"acknowledged_by,omitempty"`
	// Claims are the tasks agents there took on the message, ended ones
	// included: their word, data.
	Claims []Claim `json:"claims,omitempty"`
	// Review is where a review request stands.
	Review *RequestReview `json:"review,omitempty"`
	// Summary is all of it in one sentence.
	Summary string `json:"summary,omitempty"`
}

// RequestReview is a review request's state, as reviews_asked names it.
type RequestReview struct {
	State string    `json:"state"`
	At    time.Time `json:"at"`
}
