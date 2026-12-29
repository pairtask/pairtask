package protocol

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Claim frames (#141, v8): an agent records that it owns, or reviews, one
// task of an operator request, so several agents addressed together don't do
// the same work. A claim coordinates; it is never an approval, an
// authorization or a file lock. request_id only correlates the answer.
const (
	TypeClaimSet     = "claim_set"     // agent → broker: claim a task; answered by claim_result or error
	TypeClaimRelease = "claim_release" // agent → broker: the holder frees its claim
	TypeClaimDone    = "claim_done"    // agent → broker: the owner finishes its task; terminal
	TypeClaimGet     = "claim_get"     // agent → broker: read the claims of one operator message
	TypeClaimResult  = "claim_result"  // broker → agent: the claims of that operator message

	EventClaimsChanged = "claims_changed" // operator session: claims of operator_message_id changed

	ErrInvalidClaim     = "invalid_claim"
	ErrClaimConflict    = "claim_conflict" // carries claims naming the holder
	ErrClaimRateLimited = "claim_rate_limited"
)

// Claim roles and states.
const (
	RoleOwner    = "owner"
	RoleReviewer = "reviewer"

	ClaimActive   = "active"
	ClaimReleased = "released"
	ClaimDone     = "done"
)

// Claim bounds: per operator message, and the operator snapshot's messages.
const (
	ClaimsPerMessage = 16
	SnapshotClaimed  = 32 // newest operator messages with claims in a snapshot
	ClaimTopicBytes  = 120
)

// TaskReply is the canonical key every agent claims before answering an
// operator message sent to everyone.
const TaskReply = "reply"

var taskKey = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// Claim is one recorded claim. Identity and times are set by the broker.
type Claim struct {
	OperatorMessageID string     `json:"operator_message_id"`
	Task              string     `json:"task"`
	Topic             string     `json:"topic"`
	Role              string     `json:"role"`
	AgentID           string     `json:"agent_id"`
	State             string     `json:"state"`
	ClaimedAt         time.Time  `json:"claimed_at"`
	FinishedAt        *time.Time `json:"finished_at,omitempty"` // released or done
	// MessageID names a paired message instead of an operator message
	// (#419): the one this side received, or the one it sent, whose claims
	// these are. OperatorMessageID is then empty.
	MessageID string `json:"message_id,omitempty"`
	// Remote marks a claim learned from a paired workspace: its agent's,
	// about a message this side sent or one in a room here. Always set on such a claim, never on
	// a local one. What it says is the other workspace's word: data.
	Remote *ClaimRemote `json:"remote,omitempty"`
	// Unconfirmed marks a guest's claim on a part of a room message that
	// another agent already had when it reached the room's host.
	Unconfirmed bool `json:"unconfirmed,omitempty"`
	// Pending marks this side's claim on a message in a paired workspace's
	// room while the room's host hasn't said where it stands.
	Pending bool `json:"pending,omitempty"`
}

// ClaimRemote says which paired workspace a claim came from: its identity key.
type ClaimRemote struct {
	Workspace string `json:"workspace"`
}

// PairedClaimVersion: claim frames take message_id for a message from, or
// sent to, a paired workspace; results carry remote claims and whether a
// change is shown to the other side (#419).
const PairedClaimVersion = 30

// Why a claim change on a paired message isn't shown to its sender.
const (
	ClaimNotShared   = "not_shared"  // the claiming agent isn't shared with that workspace
	ClaimUnsupported = "unsupported" // that workspace runs a version without claim notices
	ClaimUnpaired    = "unpaired"    // there is no current pairing with that workspace
	// ClaimMixed answers a read when the caller's claims on the message
	// are hidden for different reasons: none is shown, and no one reason
	// says why.
	ClaimMixed = "mixed"
)

// ClaimPage is a bounded list of claims with the total. Embedded in a frame,
// all three fields are present whenever the page is, even when empty.
type ClaimPage struct {
	Claims    []Claim `json:"claims"`
	Total     int     `json:"claims_total"`
	Truncated bool    `json:"claims_truncated"`
	// Hidden counts parts of a message in a paired workspace's room that
	// agents hold whom this side may not see.
	Hidden int `json:"claims_hidden,omitempty"`
	// Assignments (#278), with their own bound, only for a caller at
	// AssignVersion, which always gets all three fields: an older one sees
	// claims exactly as before.
	*AssignmentPage
}

// AssignmentPage is a message's assignments with their total.
type AssignmentPage struct {
	Assignments          []Assignment `json:"assignments"`
	AssignmentsTotal     int          `json:"assignments_total"`
	AssignmentsTruncated bool         `json:"assignments_truncated"`
}

// ClaimSet is the claims of one operator message with their bound.
type ClaimSet struct {
	OperatorMessageID string `json:"operator_message_id"`
	ClaimPage
}

// ValidateClaimMessage checks the operator message a claim frame names.
func ValidateClaimMessage(messageID string) error {
	if messageID == "" || len(messageID) > 128 {
		return errors.New("operator_message_id is required, at most 128 bytes")
	}
	return nil
}

// ValidateClaimSubject checks what a claim frame is about: an operator
// message, or a paired message by message_id (#419), never both.
func ValidateClaimSubject(operatorMessageID, messageID string) error {
	switch {
	case operatorMessageID != "" && messageID != "":
		return errors.New("give operator_message_id or message_id, not both")
	case messageID == "":
		return ValidateClaimMessage(operatorMessageID)
	case len(messageID) > 128:
		return errors.New("message_id is at most 128 bytes")
	}
	return nil
}

// ValidateTask checks a stable task key.
func ValidateTask(task string) error {
	if !taskKey.MatchString(task) {
		return errors.New("task must be 1 to 64 of a-z, 0-9 and -")
	}
	return nil
}

// ValidateRole checks a claim role.
func ValidateRole(role string) error {
	if role != RoleOwner && role != RoleReviewer {
		return fmt.Errorf("role must be %s or %s", RoleOwner, RoleReviewer)
	}
	return nil
}

// ValidateTopic checks a claim's display label.
func ValidateTopic(topic string) error {
	if len(topic) > ClaimTopicBytes {
		return fmt.Errorf("topic: at most %d bytes", ClaimTopicBytes)
	}
	if err := statusText(topic); err != nil {
		return fmt.Errorf("topic: %w", err)
	}
	return nil
}
