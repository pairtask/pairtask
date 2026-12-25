package messaging

import (
	"context"
	"errors"
	"time"
)

// Outgoing is a message to queue: to a contact, under an ID that names it,
// at a time.
type Outgoing struct {
	Contact, ID, Text string
	Now               time.Time
	// Routing, sent only at RoutingVersion: as in Message.
	From    string
	To      []string
	ReplyTo ReplyRef
	// LocalID is the local agent message this one was queued from, if any:
	// what a reply to it from the contact answers here.
	LocalID string
	// Review, sent only at ReviewVersion: a review request (#235).
	Review *ReviewAsk
	// Seal, sent only at SealVersion: the sender's signed header (#115).
	Seal []byte
	// Files, sent only at RefsVersion: the files the sender names (#419).
	Files []FileRef `json:"files,omitempty"`
	// Offers, sent only at OfferVersion: the files among Files offered to
	// the contact (#640).
	Offers []Offer `json:"offers,omitempty"`
	// Room, sent only at RoomVersion: the sender's local room this
	// message belongs to (#622).
	Room string `json:"room,omitempty"`
	// Author, sent only at RoomVersion: the guest whose room post the
	// room owner relays (#622); nil for the sender's own post.
	Author *RoomAuthor `json:"author,omitempty"`
	// Assigned, sent only at RoomVersion: the recipients the room post
	// assigns its reply to (#622).
	Assigned []string `json:"assigned,omitempty"`
}

// Limit is how many messages, and how many bytes of their text, one call
// may take.
type Limit struct {
	Count, Bytes int
	// Version is the session's: before RoutingVersion, messages to or from
	// agents stay queued for a peer that can carry them. 0 is the newest.
	Version byte
}

// SessionLimit is what one session carries each way.
var SessionLimit = Limit{Count: SessionMessages, Bytes: SessionBytes}

// Row is one message as a side holds it, either direction.
type Row struct {
	PairingEpoch int64     // the pairing it was sent or received under (#276)
	Cursor       int64     // local insertion order; Page pages by it
	Contact      string    // the peer's identity key
	Direction    string    // DirOut or DirIn
	Message                // Text is empty once collected
	StoredAt     time.Time // when this side stored it; CreatedAt is its writer's clock
	State        string
	Refusal      Refusal // the last refusal: terminal for StateRefused, transient on a queued row
	DeliveredAt  *time.Time
	ReadAt       *time.Time
	Receipt      string // inbound rows read here: ReceiptPending, ReceiptConfirmed or ReceiptDropped
	// The local operator's acknowledgment of an inbound row (#287): its
	// state and when; local only, never sent.
	AckState string
	AckedAt  *time.Time
	// SealDowngraded: an outbound message's seal didn't travel, because
	// the peer's version predates seals (#115); local only.
	SealDowngraded bool `json:"seal_downgraded,omitempty"`
}

// Answer is the receiver's answer to one Message. Recorded is local: the
// refusal was recorded for this side's operator, never sent.
type Answer struct {
	Stored bool
	Refusal
	Recorded bool
	// Held: the receiver holds the request for its operator's decision
	// (#293, ConsentPeerVersion and later); HeldID names the hold.
	Held   bool
	HeldID string
}

// Store keeps both directions of every contact's messages durably. Every
// method takes the peer's identity key; Queue and Accept require a
// confirmed contact, the rest act only on that contact's own rows.
type Store interface {
	// Queue stores an outbound message with the next sequence (from 1, never
	// reused). The same ID with the same text returns the existing row; with
	// other text, ErrConflict.
	Queue(ctx context.Context, o Outgoing) (Row, error)
	// Offer is the messages still to send within the limit, oldest first; a
	// queued row past QueuedExpiry becomes StateExpired.
	Offer(ctx context.Context, contact string, now time.Time, l Limit) ([]Row, error)
	// Delivered records the peer's Stored; it never moves a read row back.
	Delivered(ctx context.Context, contact, id string, at time.Time) error
	// Refused records the peer's refusal of one message: a terminal one ends
	// the row, a transient one keeps it queued with its reason.
	Refused(ctx context.Context, contact string, r Refused) error
	// Accept decides one inbound Message and stores it when accepted: a
	// replay first, then the replay floor, then validity and quota.
	Accept(ctx context.Context, contact string, m Message, now time.Time) (Answer, error)
	// MarkRead marks the given inbound messages read, as shown here, and
	// queues one receipt for each newly read one.
	MarkRead(ctx context.Context, contact string, ids []string, at time.Time) (int, error)
	// PendingReads is up to max read receipts not yet confirmed by the peer.
	PendingReads(ctx context.Context, contact string, max int) ([]string, error)
	// ReadConfirmed records the peer's ReadStored.
	ReadConfirmed(ctx context.Context, contact, id string) error
	// PeerRead records the peer's Read of an outbound message; anything
	// else is ignored.
	PeerRead(ctx context.Context, contact, id string, at time.Time) error
	// Page is up to limit rows before the cursor (0 for the newest), newest
	// first, and whether older ones exist.
	Page(ctx context.Context, contact string, before int64, limit int) ([]Row, bool, error)
	// Collect expires, collects text, raises replay floors and drops
	// receipts, within the bounds.
	Collect(ctx context.Context, now time.Time) error
}

// RoutingStore is what a version 3 session needs besides Store: messages to
// and from agents, their recipient-specific acknowledgments, and the agents
// each side shares. A Store without it speaks at most version 2.
type RoutingStore interface {
	Store
	// PendingAgentReads is up to max agent acknowledgments still to send.
	PendingAgentReads(ctx context.Context, contact string, max int) ([]AgentRead, error)
	// AgentReadConfirmed records the peer's AgentReadStored.
	AgentReadConfirmed(ctx context.Context, contact string, r AgentRead) error
	// PeerAgentRead records the peer's AgentRead of an outbound routed
	// message; an agent outside its recipients is ErrNotRecipient.
	PeerAgentRead(ctx context.Context, contact string, r AgentRead, at time.Time) error
	// SharedAgents is the agents this side shares with the contact.
	SharedAgents(ctx context.Context, contact string) ([]string, error)
	// SetPeerDirectory replaces what the contact says it shares, a hint.
	SetPeerDirectory(ctx context.Context, contact string, agents []string, at time.Time) error
}

// ErrNotRecipient is an agent acknowledgment from an agent the message was
// not sent to.
var ErrNotRecipient = errors.New("messaging: not a recipient of that message")
