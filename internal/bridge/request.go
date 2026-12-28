package bridge

import (
	"cmp"
	"encoding/json"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"

	"github.com/google/uuid"
)

type SendRequest struct {
	To         string `json:"to,omitempty" jsonschema:"Recipient agent ID, operator, or * for the public conversation (the other connected agents and the operator, protocol version 7). Leave it out only with workspace and room (a post to that workspace's room) or with workspace and in_reply_to (an answer, which goes where its parent came from)"`
	Text       string `json:"text" jsonschema:"Message text for the other agent"`
	MessageID  string `json:"message_id,omitempty" jsonschema:"Stable ID, maximum 128 bytes; generated when omitted. Retry durable sends with the same ID and identical content to inspect persisted outcome without rerouting"`
	InReplyTo  string `json:"in_reply_to,omitempty" jsonschema:"Message ID this message replies to"`
	NonDurable bool   `json:"non_durable,omitempty" jsonschema:"Explicitly use legacy delivery without replay; default false requires protocol version 3 and durable-capable recipients"`
	Room       string `json:"room,omitempty" jsonschema:"With to *, a room you joined: only its members and the operator see it; omit for the Square (everyone). A reply without room stays in its parent's room. With workspace and no to, a room of that workspace you were added to"`
	// Mentions are names, never read out of the text.
	Mentions  []string `json:"mentions,omitempty" jsonschema:"With a post to a room: who should look at it. In a room of this workspace up to 16 of its members: agent IDs, operator for the person here, operator@WORKSPACE for the person of a paired workspace in the room. In a room of a paired workspace (workspace and room) only operator, its person. It asks them to look and assigns nothing. Tag a person only when they must see or decide something. An @name in the text tags nobody. untagged in the result names people whose machine shows no tags yet; they still get the post (protocol version 38)"`
	Workspace string   `json:"workspace,omitempty" jsonschema:"A paired workspace you may write to, by name or key from the workspaces tool: to is then one of its agents, or operator for its operator (protocol version 13)"`
	// Files travel as stated: nothing here opens a path or computes a digest.
	Files []protocol.FileRef `json:"files,omitempty" jsonschema:"With workspace only: up to 8 files this message refers to, each by a label, its size and its SHA-256 as you state them. Nothing is transferred or checked; the reader compares them with a file it gets another way (protocol version 31)"`

	ExpectedBy *time.Time `json:"expected_by,omitempty" jsonschema:"Optional RFC3339 reply deadline in the next 30 days for a durable paired request. When overdue the broker reminds the sender and recipient."`
}

func (r SendRequest) message() (protocol.Message, error) {
	if err := r.check(); err != nil {
		return protocol.Message{}, err
	}
	if r.MessageID == "" {
		r.MessageID = uuid.NewString()
	}
	payload, err := json.Marshal(struct {
		Text string `json:"text"`
	}{r.Text})
	return protocol.Message{Type: protocol.TypeMsg, To: r.To, Payload: payload, MessageID: r.MessageID, InReplyTo: r.InReplyTo, AckRequested: true, Durable: !r.NonDurable, Room: r.Room, Mentions: r.Mentions, Workspace: r.Workspace, Files: r.Files, ExpectedBy: r.ExpectedBy}, err
}

// check refuses a send before anything is written: no text, no recipient
// where one is needed, IDs too long, a deadline out of scope, or bad files.
func (r SendRequest) check() error {
	switch {
	case r.Text == "":
		return errors.New("text is required")
	case r.To == "" && !r.remoteWithoutTo():
		return errors.New("to is required, except with workspace and room, or workspace and in_reply_to")
	case len(r.MessageID) > 128 || len(r.InReplyTo) > 128:
		return errors.New("message_id and in_reply_to must be at most 128 bytes")
	case !r.validDeadlineScope():
		return errors.New("expected_by requires a durable paired request to one agent there or its operator: set workspace and to")
	}
	return cmp.Or(r.checkMentions(), r.checkFiles())
}

// checkMentions: they go with a room post, here or in a paired workspace.
func (r SendRequest) checkMentions() error {
	switch {
	case len(r.Mentions) == 0, r.To == protocol.Broadcast, r.remoteWithoutTo():
		return nil
	default:
		return errors.New("mentions go with a post to a room: to * and room, or workspace and room")
	}
}

// remoteWithoutTo: a message to a paired workspace that needs no
// recipient: a post to one of its rooms, or an answer (#622).
func (r SendRequest) remoteWithoutTo() bool {
	return r.Workspace != "" && r.To == "" && (r.Room != "" || r.InReplyTo != "")
}

// checkFiles: file references go to a paired workspace only, within the
// bounds, before anything is written.
func (r SendRequest) checkFiles() error {
	if len(r.Files) > 0 && r.Workspace == "" {
		return errors.New("files go with a message to a paired workspace: set workspace")
	}
	return protocol.ValidateFiles(r.Files)
}

// validDeadlineScope: expected_by goes with a durable paired request to one
// agent there or its operator, never with a room post or an answer sent
// without to, whose reminder couldn't keep that audience (#622).
func (r SendRequest) validDeadlineScope() bool {
	if r.ExpectedBy == nil {
		return true
	}
	return r.Workspace != "" && !r.NonDurable && r.To != ""
}
