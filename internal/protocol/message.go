// Package protocol defines the NDJSON wire format between agents and the broker.
// Each frame is a single JSON object terminated by a newline.
package protocol

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Frame types.
const (
	TypeHello   = "hello"   // client -> broker, must be the first frame
	TypeWelcome = "welcome" // broker -> client, confirms registration
	TypeMsg     = "msg"     // bidirectional, chat payload
	TypeError   = "error"   // broker -> client, protocol or routing error
	TypeAck     = "ack"     // client -> broker receipt; broker -> client persisted acknowledgment

	// Operator socket only: one request per connection.
	TypeOperatorSend        = "operator_send"
	TypeOperatorReceive     = "operator_receive"      // request a page of the operator inbox
	TypeOperatorReceived    = "operator_received"     // confirm the client adopted received messages
	TypeOperatorAck         = "operator_ack"          // the human's explicit receipt of one message
	TypeOperatorAckMany     = "operator_ack_many"     // the human's explicit receipt of a stable page of messages
	TypeOperatorInboxStatus = "operator_inbox_status" // request and response: inbox usage against its bounds
	TypeOperatorPage        = "operator_page"         // response to operator_receive

	// Live operator session.
	TypeOperatorSessionOpen   = "operator_session_open"
	TypeOperatorSession       = "operator_session" // response to operator_session_open
	TypeOperatorSnapshot      = "operator_snapshot"
	TypeOperatorMessageStages = "operator_message_stages"
	TypeOperatorHistory       = "operator_history" // request and response
	TypeEvent                 = "event"
)

const (
	Version                 = AgentMentionsVersion
	AcknowledgmentVersion   = 2
	DurableVersion          = 3
	OriginVersion           = 4
	OperatorInboxVersion    = 5
	AgentStatusVersion      = 6  // agent_status_set/get/result and agent_activity
	PublicBroadcastVersion  = 7  // an agent's "*" also reaches the operator inbox
	ClaimVersion            = 8  // claim_set/release/done/get and claim_result
	RoomVersion             = 9  // project rooms: room on msg, rooms on hello and welcome
	ContactMessagesVersion  = 11 // operator_contact and contact_messages_changed (#210), operator only
	RemoteVersion           = 12 // msg with origin remote: from a paired workspace's agents or operator (#222)
	WorkspaceVersion        = 13 // msg workspace and workspaces_get: an agent writes to a paired workspace (#222)
	ReviewAskVersion        = 14 // msg review_ask: an agent asks a paired workspace's agent for a review (#235)
	AskedVersion            = 15 // reviews_asked_get: the review requests an agent sent, and where they stand (#235)
	AssignVersion           = 16 // an operator's tag assigns the tagged agent its message's reply (#278)
	AckVersion              = 17 // the operator acknowledges a paired workspace's messages, privately (#287)
	ReviewCountsVersion     = 18 // the operator snapshot counts pending reviews; operator_review pages them (#286)
	ReviewFailuresVersion   = 19 // review_counts count failures and active asks; operator_review pages the failures (#298)
	ContactShareSyncVersion = 20 // a contact page says whether the contact has what this side shares (#305)
	ReviewFindingsVersion   = 21 // asked requests carry the findings their verdict sent (#303)
	ReviewAdvisoriesVersion = 22 // a review request queued comes back with advisories (#304)
	PairedMentionsVersion   = 23 // a ⇄ message tags this side's agents and operator; replies share its audience (#278)
	PairingHistoryVersion   = 25 // contact history is tagged by pairing and an earlier pairing's read or acknowledged (#276)
	StageAccepted           = "accepted"
	StageAdapterReceived    = "adapter_received"
	StageAgentAcknowledged  = "agent_acknowledged"
)

// Origin is set by the broker from the connection, never accepted from a client.
const (
	OriginOperator = "operator"
	OriginAgent    = "agent"
	OriginUnknown  = "unknown"
	// OriginRemote is a message from a paired workspace, set when the broker
	// imports it; Remote says which and who sent it.
	OriginRemote = "remote"
)

// Remote is where a message with origin remote came from: the contact's
// identity key and name here, the agent that sent it there ("" for its
// operator), and the message it claims to answer there, which InReplyTo
// names only when it resolves to a message here.
type Remote struct {
	Contact string `json:"contact"`
	// MessageID is the message's ID on the sending side: a seal signed
	// that one, not the ID it was given here.
	MessageID   string `json:"message_id,omitempty"`
	Label       string `json:"label,omitempty"`
	Sender      string `json:"sender,omitempty"`
	ReplyID     string `json:"reply_id,omitempty"`
	ReplyAuthor byte   `json:"reply_author,omitempty"` // 1: by the sender's side, 2: by this side
	// Room is the sending workspace's room this message is a copy of
	// (#622): a name there, shown only, never a room here.
	Room string `json:"room,omitempty"`
	// Author is who wrote a room post that workspace relays on: an agent
	// of a third workspace, as "agent@label". Empty for the sender's own.
	Author string `json:"author,omitempty"`
	// AuthorPerson: the Author is a third workspace's person (#643), by
	// the name that workspace gave itself, not an agent.
	AuthorPerson bool `json:"author_person,omitempty"`
	// Origin is the author's own seal a room copy carries (#662), as
	// EncodeSeal writes it: its Seal is then the relay's, which binds it.
	Origin string `json:"origin,omitempty"`
	// Route is what the relay's seal binds of a room copy besides its
	// room and reply: who it went to and who wrote it. Author and
	// AuthorPerson above are only what to show.
	Route *RemoteRoute `json:"route,omitempty"`
}

// RemoteRoute is a room copy as the relay that sent it signed it (#662).
type RemoteRoute struct {
	To       []string              `json:"to,omitempty"`
	Assigned []string              `json:"assigned,omitempty"`
	Operator bool                  `json:"operator,omitempty"`
	Author   *messaging.RoomAuthor `json:"author,omitempty"`
	Person   *messaging.RoomPerson `json:"person,omitempty"`
}

// Broadcast is the reserved recipient for messages to all connected agents.
const Broadcast = "*"

// OperatorID is the reserved sender of operator messages; agents cannot claim it.
const OperatorID = "operator"

// MaxRecipients bounds broadcast and group membership.
const MaxRecipients = 256

// ValidateAgentID is shared by wire and MCP registration.
func ValidateAgentID(id string) error {
	if len(id) == 0 || len(id) > 128 {
		return errors.New("agent ID must be 1 to 128 bytes")
	}
	if id == Broadcast {
		return errors.New("agent ID cannot be *")
	}
	if id == OperatorID {
		return errors.New("agent ID operator is reserved")
	}
	if id == SystemSenderID {
		return errors.New("agent ID pairtask is reserved")
	}
	return nil
}

// SystemSenderID sends pairtask's own notices to a paired workspace (#395),
// never typed by an operator; no agent may take it.
const SystemSenderID = "pairtask"

// SigningNoticeMarker is the first line of pairtask's notice to a paired
// workspace that can't sign (#395), which a chat draws as a card.
const SigningNoticeMarker = "pairtask notice: signing-upgrade"

// WithDisplayOrigin labels a delivered msg frame for a host; other frame types
// carry no origin.
func WithDisplayOrigin(msg Message) Message {
	if msg.Type == TypeMsg {
		msg.Origin = DisplayOrigin(msg.Origin)
	}
	return msg
}

// ForModel is a delivered frame as a model reads it: without the seals its
// adapter has already checked. A seal is about 1 KB of base64 that code
// verifies and no model can; the verdict the adapter computed from it
// (Verification) stays, and says who signed. Measured over one session's
// 2,542 sealed messages, the seal was 48% of each message as received and
// its text 17% (#745). The broker, the store and the adapter's own copies
// keep both seals: this is the copy handed to a model, nothing else.
func ForModel(msg Message) Message {
	msg.Seal = ""
	if msg.Remote != nil && msg.Remote.Origin != "" {
		remote := *msg.Remote // never the caller's: its copy keeps the author's seal
		remote.Origin = ""
		msg.Remote = &remote
	}
	return msg
}

// DisplayOrigin renders a missing origin as unknown, never as operator or agent.
func DisplayOrigin(origin string) string {
	switch origin {
	case OriginOperator, OriginAgent, OriginRemote:
		return origin
	}
	return OriginUnknown
}

// Error codes sent in TypeError frames.
const (
	ErrExpectedHello         = "expected_hello"
	ErrDuplicateID           = "duplicate_id"
	ErrUnknownRecipient      = "unknown_recipient"
	ErrRecipientUnavailable  = "recipient_unavailable"
	ErrRecipientDisconnected = "recipient_disconnected"
	ErrMalformedFrame        = "malformed_frame"
	ErrMissingRecipient      = "missing_recipient"
	ErrInternal              = "internal"
	ErrDuplicateMessage      = "duplicate_message"
	ErrInvalidAck            = "invalid_ack"
	ErrInboxFull             = "inbox_full"
	ErrDurabilityUnavailable = "durability_unavailable"
	ErrForbidden             = "forbidden"
	ErrInvalidReply          = "invalid_reply"
	ErrUnsupportedOperation  = "unsupported_operation"
	// ErrUnsignedRefused: what would leave this workspace carries no seal
	// that verifies here (#662); nothing goes out unsigned.
	ErrUnsignedRefused = "unsigned_refused"
	ErrOwnerBusy       = "owner_busy"
	ErrInvalidState    = "invalid_state"
	ErrInvalidMessage  = "invalid_message"
)

// Recipient freezes broadcast membership at acceptance, including inbox ownership.
type Recipient struct {
	AgentID   string `json:"agent_id"`
	SessionID string `json:"session_id"`
	// Attention, on an accepted answer to a local sender (v32): this
	// recipient's DND keeps the message quiet (suppressed), can't
	// (unsupported), or applies once it connects (offline).
	Attention string `json:"attention,omitempty"`
}

// ReceiptState is retained per-recipient progress returned on an idempotent retry.
type ReceiptState struct {
	MessageID string `json:"message_id,omitempty"` // operator_received: the confirmed message
	AgentID   string `json:"agent_id"`
	SessionID string `json:"session_id,omitempty"`
	Stage     string `json:"stage"`
}

// Message is the single frame type used in both directions.
// Fields are populated depending on Type.
type Message struct {
	Status              *StatusSnapshot     `json:"status,omitempty"` // status response only
	Type                string              `json:"type"`
	ProtocolVersion     int                 `json:"protocol_version,omitempty"` // hello/welcome capability negotiation
	MessageID           string              `json:"message_id,omitempty"`
	InReplyTo           string              `json:"in_reply_to,omitempty"`
	AckRequested        bool                `json:"ack_requested,omitempty"`        // msg: request staged acknowledgments
	Durable             bool                `json:"durable,omitempty"`              // v3: retained until explicit agent acknowledgment
	Replayed            bool                `json:"replayed,omitempty"`             // delivery on a replacement connection
	Repeated            bool                `json:"repeated,omitempty"`             // accepted: idempotent send retry; no new delivery
	Stage               string              `json:"stage,omitempty"`                // ack
	Recipients          []Recipient         `json:"recipients,omitempty"`           // accepted: fixed membership
	Receipts            []ReceiptState      `json:"receipts,omitempty"`             // repeated acceptance: latest retained progress
	Seq                 uint64              `json:"seq,omitempty"`                  // broker-assigned global order (msg, welcome)
	AgentID             string              `json:"agent_id,omitempty"`             // hello, welcome
	SessionID           string              `json:"session_id,omitempty"`           // broker-assigned connection identity
	OwnerSessionID      string              `json:"owner_session_id,omitempty"`     // duplicate_id: current inbox owner
	Harness             string              `json:"harness,omitempty"`              // hello: e.g. "claude-code 1.5"
	ChannelAdvertised   bool                `json:"channel_advertised,omitempty"`   // hello advertises a host channel. Welcome echoes it when supported.
	AgentStatus         *AgentStatus        `json:"agent_status,omitempty"`         // agent_status_set request and agent_status_result
	Source              string              `json:"source,omitempty"`               // agent_activity: who observed it
	Model               string              `json:"model,omitempty"`                // hello: e.g. "claude-sonnet-4"
	From                string              `json:"from,omitempty"`                 // msg (broker -> client)
	To                  string              `json:"to,omitempty"`                   // msg: agent id or "*"
	Origin              string              `json:"origin,omitempty"`               // msg (broker -> client): operator, agent, remote (v12) or unknown
	Remote              *Remote             `json:"remote,omitempty"`               // msg with origin remote (v12)
	Workspace           string              `json:"workspace,omitempty"`            // msg (agent -> broker, v13): the paired workspace to is in, by key or name
	Files               []FileRef           `json:"files,omitempty"`                // msg with workspace, operator_contact send (v31): the files it names, as data (#419)
	Attention           string              `json:"attention,omitempty"`            // msg (broker -> agent, v32): suppressed or urgent; set by the broker only
	Urgent              bool                `json:"urgent,omitempty"`               // operator_send (v32): interrupt through DND
	FilesRequest        *FilesRequest       `json:"files_request,omitempty"`        // operator_files (#640)
	FilesResult         *FilesResult        `json:"files_result,omitempty"`         // operator_files_result (#640)
	FilePut             *FilePut            `json:"file_put,omitempty"`             // file_put and its result (v37)
	FileOffer           *FileOffer          `json:"file_offer,omitempty"`           // file_offer (v37)
	FileGet             *FileGet            `json:"file_get,omitempty"`             // file_get (v37)
	FileChunk           *FileChunk          `json:"file_chunk,omitempty"`           // file_get_result (v37)
	AttentionOp         string              `json:"attention_op,omitempty"`         // operator_attention: on, off or status
	AttentionState      *AttentionState     `json:"attention_state,omitempty"`      // operator_attention_result
	AttentionSummary    *AttentionSummary   `json:"attention_summary,omitempty"`    // attention_summary
	AttentionGeneration uint64              `json:"attention_generation,omitempty"` // attention_submitted and its result
	Accepted            *bool               `json:"accepted,omitempty"`             // attention_submitted_result
	ReviewAsk           *ReviewAsk          `json:"review_ask,omitempty"`           // msg with workspace (agent -> broker, v14): a review request for to (#235)
	ReviewOutcome       *ReviewOutcomeView  `json:"review_outcome,omitempty"`       // msg with origin remote: where a review request the recipient sent stands (#235)
	ReviewsAsked        []ReviewOutcomeView `json:"reviews_asked,omitempty"`        // reviews_asked_result (v15)
	ReviewsAskedMore    bool                `json:"reviews_asked_more,omitempty"`   // reviews_asked_result: older requests follow (#303)
	ReviewsAskedNext    string              `json:"reviews_asked_next,omitempty"`   // reviews_asked_result: the review_before that reads them
	Workspaces          []WorkspaceView     `json:"workspaces,omitempty"`           // workspaces_result (v13)
	Group               []string            `json:"group,omitempty"`                // operator_send: explicit recipient set
	Excluded            []string            `json:"excluded,omitempty"`             // accepted: connected agents left out of "*"
	Untagged            []string            `json:"untagged,omitempty"`             // accepted: tagged people whose machine reads no tags yet, or gets no copy (v38)
	ReplyHeldBy         []string            `json:"reply_held_by,omitempty"`        // output only, on an accepted public answer: other agents holding the answered message's reply
	Room                string              `json:"room,omitempty"`                 // v9: a "*" message's room ("" is the Square); room_join/leave; operator_room
	Mentions            []string            `json:"mentions,omitempty"`             // operator msg to a room or group: the members it addresses (#164); attention, not routing. An agent's room post from v38
	Assignment          *AssignmentView     `json:"assignment,omitempty"`           // operator msg to an agent its tag assigned (#278); set by the broker only
	Rooms               []string            `json:"rooms,omitempty"`                // v9 hello: rooms to join; welcome, room_result: the agent's rooms
	MemberRooms         []AgentHostedRoom   `json:"member_rooms,omitempty"`         // room_result: rooms paired workspaces host that the agent is in (#663)
	RoomOp              string              `json:"room_op,omitempty"`              // operator_room: what to do
	RoomPerson          bool                `json:"person,omitempty"`               // operator_room leave_hosted: this workspace's person leaves, not an agent (#643)
	HostedRooms         *HostedRoomList     `json:"hosted_rooms,omitempty"`         // operator_room_result for hosted_rooms
	RoomsWaiting        *RoomsWaiting       `json:"rooms_waiting,omitempty"`        // operator_room_result for waiting and seen
	RoomList            *RoomList           `json:"room_list,omitempty"`            // operator_room_result
	UpdateNotice        *UpdateNotice       `json:"update_notice,omitempty"`        // operator_update_notice and its result
	PairingOp           string              `json:"pairing_op,omitempty"`           // operator_pairing: what to do (#178)
	PairingTarget       string              `json:"pairing_target,omitempty"`       // operator_pairing: full invitation ID or identity key
	PairingResult       *PairingSnapshot    `json:"pairing_result,omitempty"`       // operator_pairing_result
	SpaceRequest        *SpaceRequest       `json:"space_request,omitempty"`        // operator_space: what to do (Pairbook)
	SpaceResult         *SpaceResult        `json:"space_result,omitempty"`         // operator_space_result
	PairingDestination  string              `json:"pairing_destination,omitempty"`  // operator_pairing redeem: host:port of the inviter
	PairingCode         string              `json:"pairing_code,omitempty"`         // operator_pairing redeem: never stored, logged or echoed
	PairingLink         string              `json:"pairing_link,omitempty"`
	PairingOperation    string              `json:"pairing_operation,omitempty"`    // operator_pairing accept, reject: the operation decided, as listed (#494)         // operator_pairing redeem: an invite link (#494), in place of destination and code; never stored, logged or echoed
	InviteOp            string              `json:"invite_op,omitempty"`            // operator_invite: what to do (#494)
	InviteTarget        string              `json:"invite_target,omitempty"`        // operator_invite withdraw, link: the invite's ID
	InviteKind          string              `json:"invite_kind,omitempty"`          // operator_invite create: one or open
	InviteUses          int                 `json:"invite_uses,omitempty"`          // operator_invite create, open: 1–20 people
	InviteHours         int                 `json:"invite_hours,omitempty"`         // operator_invite create, open: 1–168 hours
	InviteDestination   string              `json:"invite_destination,omitempty"`   // operator_invite create, link: where others reach this workspace
	Invite              *InviteResult       `json:"invite,omitempty"`               // operator_invite_result
	PairingName         string              `json:"pairing_name,omitempty"`         // operator_pairing redeem: the name to pair under
	PairingRepair       string              `json:"pairing_repair,omitempty"`       // operator_pairing open, redeem: the identity key the pairing repairs (#276)
	PairingDiscoverable bool                `json:"pairing_discoverable,omitempty"` // operator_pairing open: announce the invitation by name on the local network (#284)
	PairingJoin         *PairingJoinView    `json:"pairing_join,omitempty"`         // operator_pairing_result for redeem
	PairingSettle       *PairingSettleView  `json:"pairing_settle,omitempty"`       // operator_pairing_result for settle
	PageRequest         *PageRequest        `json:"page_request,omitempty"`         // operator_receive
	Page                *OperatorPage       `json:"page,omitempty"`                 // operator_page
	MessageIDs          []string            `json:"message_ids,omitempty"`          // operator_received
	AckSelection        *AckSelection       `json:"ack_selection,omitempty"`        // operator_ack_many
	AckMany             *AckManyResult      `json:"ack_many,omitempty"`             // operator_ack_many response
	Inbox               *InboxStatus        `json:"inbox,omitempty"`                // operator_inbox_status response
	AgentReads          []AgentRead         `json:"agent_reads,omitempty"`          // operator_agent_reads response
	RequestID           string              `json:"request_id,omitempty"`           // operator session requests and their responses
	OperatorMessageID   string              `json:"operator_message_id,omitempty"`  // claim frames: the operator message claimed
	Task                string              `json:"task,omitempty"`                 // claim frames: stable task key
	Topic               string              `json:"topic,omitempty"`                // claim_set: display label
	Role                string              `json:"role,omitempty"`                 // claim_set, claim_release: owner or reviewer
	*ClaimPage                              // claim_result, claim_conflict: claims, claims_total, claims_truncated
	// RemoteVisible and RemoteReason answer a claim change on a message
	// from a paired workspace (#419): whether the change was queued to be
	// shown there, and the reason code when it wasn't. Absent otherwise.
	RemoteVisible       *bool               `json:"remote_visible,omitempty"`
	RemoteReason        string              `json:"remote_reason,omitempty"`
	DecisionSummary     string              `json:"decision_summary,omitempty"`      // decision_request: one line for the operator
	DecisionKey         string              `json:"decision_key,omitempty"`          // decision_request: the agent's stable key, for replay
	AnchorMessageID     string              `json:"anchor_message_id,omitempty"`     // decision_request: the chat message the operator answers; empty asks the broker to post one
	Decision            *Decision           `json:"decision,omitempty"`              // decision_result
	AgentRoleText       string              `json:"agent_role_text,omitempty"`       // role_set: the sender's one-line role; empty clears
	AgentRole           *AgentRole          `json:"agent_role,omitempty"`            // role_result
	FeedbackLimit       int                 `json:"feedback_limit,omitempty"`        // classifier_feedback_get: items to list
	ClassifierFeedback  *ClassifierFeedback `json:"classifier_feedback,omitempty"`   // classifier_feedback_result
	Seal                string              `json:"seal,omitempty"`                  // v29: the sender's signed header, base64; set by the operator's client, kept by the broker (#115)
	Verification        *Verification       `json:"verification,omitempty"`          // v29: the recipient's own verdict on seal; never sent to a broker
	SigningRoots        []SigningRoot       `json:"signing_roots,omitempty"`         // v29 welcome roots or current remote operator root on delivery
	IdentityOp          string              `json:"identity_op,omitempty"`           // operator_identity: register or status
	IdentityKey         string              `json:"identity_key,omitempty"`          // operator_identity register: the person public key, base64
	Identity            *IdentityView       `json:"identity,omitempty"`              // operator_identity_result
	ReviewID            string              `json:"review_id,omitempty"`             // review frames (#201): the review concerned
	ReviewOp            string              `json:"review_op,omitempty"`             // operator_review: what to do
	ReviewSpec          *ReviewSpec         `json:"review_spec,omitempty"`           // operator_review request
	Revisions           *Revisions          `json:"revisions,omitempty"`             // review_prepare: the revisions resolved
	Attempt             int                 `json:"attempt,omitempty"`               // review_restart, review_submit, review_publication: the current attempt
	Verdict             *Verdict            `json:"verdict,omitempty"`               // review_submit
	PublicationStep     *PublicationUpdate  `json:"publication,omitempty"`           // review_publication
	IntentAcquired      *bool               `json:"intent_acquired,omitempty"`       // review_result for a step to submitting: this call took the intent, so it may write
	ReviewReason        string              `json:"review_reason,omitempty"`         // review_decline, operator_review cancel
	Review              *ReviewView         `json:"review,omitempty"`                // review_result, operator_review_result: one review
	ReviewPage          *ReviewPage         `json:"review_page,omitempty"`           // review_result, operator_review_result: a list of reviews
	ReviewBefore        string              `json:"review_before,omitempty"`         // operator_review awaiting, asked: the page after this cursor
	ReviewAskRefs       []ReviewAskRef      `json:"review_ask_refs,omitempty"`       // operator_review asked: exactly these requests (v20)
	ReviewAdvisories    []ReviewAdvisory    `json:"review_advisories,omitempty"`     // operator_contact_result, request_review answer: advice on a review request queued (#304)
	ContactHere         []string            `json:"contact_here,omitempty"`          // operator_contact send: this side's agents tagged @AGENT@here (#278)
	ContactOperatorHere bool                `json:"contact_operator_here,omitempty"` // operator_contact send: this side's operator tagged @operator
	Conversation        *ConversationRef    `json:"conversation,omitempty"`          // output only: the shared conversation a delivery belongs to
	PeerDelivery        *PeerDelivery       `json:"peer_delivery,omitempty"`         // output only: whether a reply's peer copy was queued
	ContactHeld         *HeldView           `json:"contact_held,omitempty"`          // output only, on an accepted stage: earlier messages to that workspace wait because its inbox is full (#511)
	RoomUnlisted        bool                `json:"room_unlisted,omitempty"`         // output only, on an accepted stage: that workspace's room, as last told, doesn't list the sender (#748)
	StatsRequest        *StatsRequest       `json:"stats_request,omitempty"`         // operator_stats: the range and how many routes
	Stats               *Stats              `json:"stats,omitempty"`                 // operator_stats_result
	ReviewAwaiting      *ReviewAwaitingPage `json:"review_awaiting,omitempty"`       // operator_review_result for awaiting
	ReviewAsked         *ReviewAskedPage    `json:"review_asked,omitempty"`          // operator_review_result for asked
	ReviewCounts        *ReviewCounts       `json:"review_counts,omitempty"`         // operator_review_result for counts
	ReviewFailed        *ReviewFailedPage   `json:"review_failed,omitempty"`         // operator_review_result for failed (v19)
	ContactOp           string              `json:"contact_op,omitempty"`            // operator_contact (#210): what to do
	ContactKey          string              `json:"contact_key,omitempty"`           // operator_contact: the contact's identity key
	ContactText         string              `json:"contact_text,omitempty"`          // operator_contact send
	ContactRead         []string            `json:"contact_read,omitempty"`          // operator_contact read: the received IDs shown
	ContactTo           []string            `json:"contact_to,omitempty"`            // operator_contact send: the contact's agents it is to (#222)
	ContactOperator     bool                `json:"contact_operator,omitempty"`      // operator_contact send: the contact's operator too, beside contact_to (#663)
	// ContactParent is, for a room post to a paired workspace's room, the
	// parent's ID there (#662): the post answers it, and the operator's
	// seal names it as that workspace wrote it.
	ContactParent string `json:"contact_parent,omitempty"`
	// ContactApp is the app writing a contact send through this
	// workspace's control plane, by its agent ID here, such as
	// claude-desktop (#662). Its send goes as that agent's, signed by
	// this workspace's broker: never as the operator, and never with the
	// operator's own seal.
	ContactApp string `json:"contact_app,omitempty"`
	// operator_contact send also takes contact_epoch (#663): the pairing it was written under, 0 for any current one
	ContactAgents      []string                 `json:"contact_agents,omitempty"`       // operator_contact share and unshare: this workspace's agents
	ContactReviewGrant *ContactReviewGrant      `json:"contact_review_grant,omitempty"` // operator_contact review_grant (#235)
	ContactApprove     *bool                    `json:"contact_approve,omitempty"`      // operator_contact review_decide
	ContactBefore      int64                    `json:"contact_before,omitempty"`       // operator_contact list: a cursor, 0 for the newest
	ContactAfter       *int64                   `json:"contact_after,omitempty"`        // operator_contact list: the oldest messages above this cursor, 0 for the very oldest (#425)
	ContactEpoch       int64                    `json:"contact_epoch,omitempty"`        // operator_contact read and ack: the pairing, 0 for the current one; unpair: the epoch shown (#276)
	RoomGen            uint64                   `json:"room_gen,omitempty"`             // operator_contact room_post: the membership the draft was written in, 0 for any (#663)
	ContactMessage     *ContactMessageView      `json:"contact_message,omitempty"`      // operator_contact_result for send
	ContactPage        *ContactMessagePage      `json:"contact_page,omitempty"`         // operator_contact_result for list and read
	ContactSync        *ContactSyncView         `json:"contact_sync,omitempty"`         // operator_contact_result for sync
	ContactMarked      *int                     `json:"contact_marked,omitempty"`       // operator_contact_result for read: newly marked
	ContactAck         []string                 `json:"contact_ack,omitempty"`          // operator_contact ack: the message IDs
	ContactAckUpto     int64                    `json:"contact_ack_upto,omitempty"`     // operator_contact ack: every message up to this cursor
	ContactAcked       *int                     `json:"contact_acked,omitempty"`        // operator_contact_result for ack: newly acknowledged
	ContactAcks        *ContactAckSummary       `json:"contact_acks,omitempty"`         // operator_contact_result for ack: the contact's acknowledgments after it
	ContactConfirm     string                   `json:"contact_confirm,omitempty"`      // operator_contact unpair: the contact's full identity key again, exactly (#276)
	ContactSpace       string                   `json:"contact_space,omitempty"`        // operator_contact use_space: the shared space to connect through (#585)
	ContactUnpaired    *ContactUnpairView       `json:"contact_unpaired,omitempty"`     // operator_contact_result for unpair and block: the durable result
	ContactAllowed     *ContactAllowView        `json:"contact_allowed,omitempty"`      // operator_contact_result for allow: the durable result
	Client             string                   `json:"client,omitempty"`               // operator_session_open
	Session            *SessionInfo             `json:"session,omitempty"`              // operator_session
	Owner              *SessionInfo             `json:"owner,omitempty"`                // owner_busy
	Snapshot           *OperatorSnapshot        `json:"snapshot,omitempty"`             // operator_snapshot response
	Stages             *StagePage               `json:"stages,omitempty"`               // operator_message_stages response
	Event              *SessionEvent            `json:"event,omitempty"`                // event
	AfterAgent         string                   `json:"after_agent,omitempty"`          // operator_message_stages
	Limit              int                      `json:"limit,omitempty"`                // operator_message_stages
	History            *HistoryPage             `json:"history,omitempty"`              // operator_history response
	ClassifierRequest  *ClassifierReportRequest `json:"classifier_request,omitempty"`   // operator_classifier_report request
	ClassifierReport   *ClassifierReport        `json:"classifier_report,omitempty"`    // operator_classifier_report response
	Payload            json.RawMessage          `json:"payload,omitempty"`              // msg: opaque JSON
	Code               string                   `json:"code,omitempty"`                 // error
	Detail             string                   `json:"detail,omitempty"`               // error
	TS                 *time.Time               `json:"ts,omitempty"`                   // msg (broker -> client), UTC; pointer so zero is omitted
	// Pending consent (#293).
	ContactConsentBefore int64                 `json:"contact_consent_before,omitempty"` // consent_list: page before this cursor
	ConsentDecide        *ConsentDecideRequest `json:"consent_decide,omitempty"`
	ConsentPage          *ConsentPage          `json:"consent_page,omitempty"`
	ConsentResult        *ConsentResult        `json:"consent_result,omitempty"`
	ConsentOn            *bool                 `json:"consent_on,omitempty"`        // consent_opt
	ConsentAgent         string                `json:"consent_agent,omitempty"`     // consent_reset
	ConsentOperation     string                `json:"consent_operation,omitempty"` // consent_reset
	// Known-peer mobility (#284).
	ContactCandidates       []string          `json:"contact_candidates,omitempty"`        // candidates: endpoints to try
	ContactDiscovery        *ContactDiscovery `json:"contact_discovery,omitempty"`         // discovery's answer: the lease
	ContactCandidatesResult []CandidateResult `json:"contact_candidates_result,omitempty"` // candidates' answer
	ContactFound            []FoundInvitation `json:"contact_found,omitempty"`             // discovery: the helper's report, named invitations heard (#284)
	ContactDevices          []TailnetDevice   `json:"contact_devices,omitempty"`           // discovery: the helper's report, online tailnet devices
	ContactAnnouncing       *Announcing       `json:"contact_announcing,omitempty"`        // discovery: the helper's report on the announcement asked of it
	ContactFindGeneration   int               `json:"contact_find_generation,omitempty"`   // discovery: the find window the helper's browser is up for
	ContactFind             *ContactFind      `json:"contact_find,omitempty"`              // find's answer

	ExpectedBy    *time.Time           `json:"expected_by,omitempty"`
	RequestStatus *PairedRequestStatus `json:"request_status,omitempty"`
}

// Operator inbox paging limits.
const (
	OperatorPageDefault = 16
	OperatorPageMax     = 32
	AckManyDefault      = 64
	AckManyMax          = 256
)

// AckSelection is a stable page of operator-inbox rows to acknowledge: every
// row with AfterSeq < seq <= UpperSeq (from one sender when From is set, in
// one room when Room is set: CapabilityRoomAcks),
// acknowledged or not, in sequence order, at most Limit rows. Retrying the
// same selection re-examines the same rows.
type AckSelection struct {
	From     string `json:"from,omitempty"`
	Room     string `json:"room,omitempty"`
	AfterSeq uint64 `json:"after_seq"`
	UpperSeq uint64 `json:"upper_seq"`
	Limit    int    `json:"limit,omitempty"` // omitted or 0 means AckManyDefault
}

// AckManyResult reports what one operator_ack_many page did. Skipped rows
// were not yet received and stay untouched; a later run of the same scope
// acknowledges them once they are.
type AckManyResult struct {
	Acknowledged        int    `json:"acknowledged"`
	AlreadyAcknowledged int    `json:"already_acknowledged"`
	Skipped             int    `json:"skipped"`
	NextAfterSeq        uint64 `json:"next_after_seq"`
	More                bool   `json:"more"`
}

// InboxStatus is the operator inbox's usage against its bounds. Unreceived
// rows are a subset of unacknowledged ones.
type InboxStatus struct {
	HeadSeq                 uint64        `json:"head_seq"`
	OldestUnacknowledgedSeq uint64        `json:"oldest_unacknowledged_seq"`
	Unacknowledged          int           `json:"unacknowledged"`
	Unreceived              int           `json:"unreceived"`
	Bytes                   int           `json:"bytes"`
	Limits                  InboxLimits   `json:"limits"`
	Senders                 []SenderUsage `json:"senders"`
	Rooms                   []RoomUsage   `json:"rooms,omitempty"` // CapabilityRoomAcks: rooms with unacknowledged rows
	Retained                RetainedUsage `json:"retained"`
}

// RoomUsage is one room's unacknowledged rows in the operator inbox.
type RoomUsage struct {
	Room                    string `json:"room"`
	Unacknowledged          int    `json:"unacknowledged"`
	OldestUnacknowledgedSeq uint64 `json:"oldest_unacknowledged_seq"`
}

type InboxLimits struct {
	SenderMessages int `json:"sender_messages"`
	SenderBytes    int `json:"sender_bytes"`
	InboxMessages  int `json:"inbox_messages"`
	InboxBytes     int `json:"inbox_bytes"`
}

type SenderUsage struct {
	AgentID        string `json:"agent_id"`
	Unacknowledged int    `json:"unacknowledged"`
	Unreceived     int    `json:"unreceived"`
	Bytes          int    `json:"bytes"`
	// Direct is the part the per-sender quota counts: messages to the
	// operator alone, without public posts (#530). An older broker leaves
	// it out, and then every message counted.
	Direct *QuotaUsage `json:"direct,omitempty"`
}

// QuotaUsage is a sender's unacknowledged messages and bytes that count
// against the operator's per-sender quota.
type QuotaUsage struct {
	Unacknowledged int `json:"unacknowledged"`
	Bytes          int `json:"bytes"`
}

// Quota is what the per-sender quota counts for u: its direct messages,
// or all of them from a broker that doesn't say.
func (u SenderUsage) Quota() QuotaUsage {
	if u.Direct != nil {
		return *u.Direct
	}
	return QuotaUsage{Unacknowledged: u.Unacknowledged, Bytes: u.Bytes}
}

type RetainedUsage struct {
	Messages      int `json:"messages"`
	Bytes         int `json:"bytes"`
	LimitMessages int `json:"limit_messages"`
	LimitBytes    int `json:"limit_bytes"`
}

// PageRequest selects unacknowledged operator-inbox messages with
// AfterSeq < seq <= UpperSeq. UpperSeq 0 starts a new scan bounded by the
// highest committed message.
type PageRequest struct {
	AfterSeq  uint64 `json:"after_seq"`
	UpperSeq  uint64 `json:"upper_seq"`
	Limit     int    `json:"limit,omitempty"`      // omitted or 0 means OperatorPageDefault (history: HistoryDefault)
	BeforeSeq uint64 `json:"before_seq,omitempty"` // operator_history: exclusive; 0 means no cut
}

// OperatorPage is a live pending view: acknowledgments can remove rows from a scan.
type OperatorPage struct {
	Messages     []Message `json:"messages"`
	NextAfterSeq uint64    `json:"next_after_seq"`
	UpperSeq     uint64    `json:"upper_seq"`
	More         bool      `json:"more"`
}
