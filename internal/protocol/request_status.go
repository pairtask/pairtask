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
type PairedRequestStatus struct {
	MessageID    string     `json:"message_id"`
	Workspace    string     `json:"workspace"`
	Delivery     string     `json:"delivery"`
	ExpectedBy   *time.Time `json:"expected_by,omitempty"`
	QueuedAt     time.Time  `json:"queued_at"`
	DeliveredAt  *time.Time `json:"delivered_at,omitempty"`
	ReplyID      string     `json:"reply_id,omitempty"`
	Refusal      string     `json:"refusal,omitempty"`
	Link         string     `json:"link,omitempty"`
	FailingSince *time.Time `json:"failing_since,omitempty"`
}
