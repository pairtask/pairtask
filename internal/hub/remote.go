package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/review"
	"github.com/pairtask/pairtask/internal/store"
)

// Messages between this side's agents and a paired workspace (#222). A
// message from the contact to agents is staged when its session stores it;
// the loop imports it into their durable inboxes, since it owns the
// sequence, and hands it to those connected at v12. An agent's reply to one
// goes back to the contact, and its acknowledgment too.

// importBatch is how many staged messages one page holds; importPass how
// many one pass tries, so ones a full inbox holds back never keep the
// others waiting.
const (
	importBatch = 64
	importPass  = 1024
)

// importsDue asks the loop for an import pass, after something that may
// let a held-back message in: a scan going on past it will start again
// from the oldest. Safe from any goroutine; it never blocks.
func (h *Hub) importsDue() {
	h.rescan.Store(true)
	h.importPass()
}

// importPass asks the loop for the next pass, which goes on with a scan.
// It rides on the background signal.
func (h *Hub) importPass() {
	h.importDue.Store(true)
	select {
	case h.pair.changed <- struct{}{}:
	default: // one is due already
	}
}

// background is the loop's work behind the signal: announcements, and an
// import pass when one is due.
func (h *Hub) background(ctx context.Context, clients map[string]*Client) {
	h.processDueDeadlines(ctx, clients)
	h.announceBackground()
	if h.importDue.Swap(false) {
		h.drainImports(ctx, clients)
	}
	if h.copiesDue.Swap(false) {
		h.drainRoomCopies(ctx)
	}
	if h.consent.check.Swap(false) {
		h.noteConsent(ctx)
	}
	h.announceConflicts()
}

// flushRefusalSummaries stages the summaries of refusals counted past an
// agent's bound whose last summary it acknowledged (#302).
func (h *Hub) flushRefusalSummaries(ctx context.Context) {
	if _, err := h.store.PeerMessages().FlushRefusalSummaries(ctx, time.Now()); err != nil {
		h.log.Info("refusal summaries not staged", "err", err)
	}
}

// drainImports imports what is staged, oldest first, a bounded pass at a
// time: a pass goes on from where the last one stopped, so ones a full
// inbox holds back never hide later ones, and asks for the next until the
// scan reaches the end. Those still held back wait for an acknowledgment,
// a round or a grant to start a scan again, even one asked for mid-scan.
func (h *Hub) drainImports(ctx context.Context, clients map[string]*Client) {
	if h.store == nil {
		return // a hub without storage stages nothing
	}
	if h.importAt == 0 {
		h.rescan.Store(false) // this scan sees everything staged before it
		h.flushRefusalSummaries(ctx)
	}
	for tried := 0; tried < importPass; tried += importBatch {
		if h.importPage(ctx, clients) {
			return
		}
	}
	h.importPass()
}

// importPage imports one page of the scan; done when the pass has nothing
// further to do.
func (h *Hub) importPage(ctx context.Context, clients map[string]*Client) bool {
	pending, err := h.store.PendingImportsAfter(ctx, h.importAt, importBatch)
	if err != nil {
		h.log.Error("staged messages not read", "error", err)
		return true
	}
	for _, imp := range pending {
		h.importOne(ctx, clients, imp)
		h.importAt = imp.Order
	}
	if len(pending) == importBatch {
		return false
	}
	h.importAt = 0 // the scan reached the end
	if h.rescan.Load() {
		h.importPass()
	}
	return true
}

// importOne imports one staged message at the next sequence, which only an
// import uses, and hands it to its recipients connected now. One allowed
// for a session that no longer owns the broker is withheld instead (#293).
func (h *Hub) importOne(ctx context.Context, clients map[string]*Client, imp store.RemoteImport) {
	if h.consentFenced(imp) {
		h.withholdConsent(ctx, imp)
		return
	}
	imp.Sessions = remoteSessions(clients, imp.Recipients)
	result, err := h.store.ImportRemote(ctx, imp, h.seq+1, time.Now())
	if err != nil {
		h.importHeld(err)
		return
	}
	if result.Changed && result.State == store.ImportImported {
		h.importDone(ctx, clients, imp, result)
	}
	if result.ReviewID != "" {
		h.emit(protocol.SessionEvent{Kind: protocol.EventReviewsChanged, ReviewID: result.ReviewID})
	}
	if result.Changed && imp.IsReview() {
		h.SyncMessages(imp.Contact) // the request's outcome leaves at once
	}
}

// importDone delivers a message this call imported; a guest's room post
// goes on to the room's other guests too (#622).
func (h *Hub) importDone(ctx context.Context, clients map[string]*Client, imp store.RemoteImport, result store.ImportResult) {
	h.seq++
	h.deliverImport(clients, result)
	if result.Msg.Room == "" {
		return
	}
	h.drainRoomCopies(ctx)        // a guest's room post goes on to the room's other guests
	if len(result.Excluded) > 0 { // its author's notice left with the drain, or waits staged
		h.log.Info("guest room post missed members", "room", result.Msg.Room, "message_id", result.Msg.MessageID, "missed", result.Excluded)
	}
}

// importHeld logs why an import waits, unless a full inbox, taken IDs or
// an ended pairing hold it, which a later pass retries or settles.
func (h *Hub) importHeld(err error) {
	if slices.ContainsFunc(retriedImports, func(r error) bool { return errors.Is(err, r) }) {
		return
	}
	h.log.Error("staged message not imported", "error", err)
}

// retriedImports hold an import back for a later pass: a full inbox, IDs
// all taken, the open reviews at their bound, a paused contact, or one
// unpaired or paired again since the import was staged, which the unpair
// settles (#276): a race, not a fault.
var retriedImports = []error{store.ErrInboxFull, store.ErrLocalIDsTaken, review.ErrFull, store.ErrPaused, store.ErrUnpaired}

// deliverImport hands an imported message to its recipients connected now.
func (h *Hub) deliverImport(clients map[string]*Client, result store.ImportResult) {
	for _, r := range result.Recipients {
		if c := sessionOwner(clients, r); c != nil {
			msg := recipientFrame(result.Msg, r.AgentID, result.Assigned)
			msg.ReviewOutcome = protocol.OutcomeFor(msg.ReviewOutcome, c.ProtocolVersion)
			h.enqueue(clients, c, msg)
		}
	}
}

// remoteSessions are the recipients connected at a version that shows a
// remote origin; the others get it when such a session claims their inbox.
func remoteSessions(clients map[string]*Client, agents []string) map[string]string {
	sessions := map[string]string{}
	for _, agent := range agents {
		if c := clients[agent]; c != nil && c.ProtocolVersion >= protocol.RemoteVersion {
			sessions[agent] = c.SessionID
		}
	}
	return sessions
}

// remoteAcknowledged sends an agent's acknowledgment of an imported
// message, queued with it, to its contact. Any acknowledgment may free
// inbox room a staged message waits for.
func (h *Hub) remoteAcknowledged(msg protocol.Message, report store.AckReport) {
	if msg.Stage != protocol.StageAgentAcknowledged {
		return
	}
	h.importsDue()
	if report.RemoteContact != "" {
		h.SyncMessages(report.RemoteContact)
	}
}

// routeRemote routes an agent's message to a paired workspace, and reports
// whether it was one: a message naming a workspace, or a reply to one
// imported from a workspace. It is kept in history and queued in one
// transaction, and leaves at once over a live link.
func (h *Hub) routeRemote(ctx context.Context, clients map[string]*Client, in Inbound) bool {
	route, remote, rerr := h.remoteRoute(ctx, in)
	if !remote && len(in.Msg.Files) > 0 {
		remote, rerr = true, errLocalFiles
	}
	if !remote {
		return false
	}
	if rerr == nil {
		rerr = h.sendRemote(ctx, clients, in, route)
	}
	if rerr != nil {
		h.keepRefusal(ctx, in, route.contact, rerr)
	}
	if rerr != nil {
		h.enqueue(clients, in.From, rerr.frame(in.Msg.MessageID))
	}
	return true
}

// refsUnsupportedDetail is what a sender hears, agent or operator, of a
// message with file references for a workspace known to be older.
const refsUnsupportedDetail = "that workspace's pairtask predates file references; nothing was queued. Send the message without files, or after that workspace updates"

// errLocalFiles refuses file references on a message that stays here.
var errLocalFiles = &routingError{protocol.ErrMalformedFrame, "files go with a message to a paired workspace: name its workspace, or answer a message from one"}

// remoteRoute is how an agent's message reaches a paired workspace: the
// contact, and the store call that queues it.
type remoteRoute struct {
	contact string
	queue   func(ctx context.Context, out protocol.Message, text string, at time.Time) (store.RemoteReplyResult, error)
}

// remoteRoute is the route of a message for a paired workspace; remote is
// false for any other message.
func (h *Hub) remoteRoute(ctx context.Context, in Inbound) (remoteRoute, bool, *routingError) {
	if in.Msg.Workspace != "" {
		route, rerr := h.workspaceRoute(ctx, in)
		return route, true, rerr
	}
	if in.Msg.InReplyTo == "" || roomAnswer(in.Msg) {
		return remoteRoute{}, false, nil
	}
	parent, found, err := h.store.RemoteParent(ctx, in.Msg.InReplyTo)
	if err != nil || !found {
		return remoteRoute{}, false, nil
	}
	return h.replyRoute(in, parent), true, nil
}

// roomAnswer: a public answer in a room here. Its room is its parent's
// (replyRoom), so a guest's post is answered in the room, where its copies
// go to every member's workspace, and not to that guest alone.
func roomAnswer(msg protocol.Message) bool {
	return msg.To == protocol.Broadcast && msg.Room != ""
}

// replyRoute answers an imported message, back to the workspace it came from.
func (h *Hub) replyRoute(in Inbound, parent store.RemoteImport) remoteRoute {
	return remoteRoute{parent.Contact, func(ctx context.Context, out protocol.Message, text string, at time.Time) (store.RemoteReplyResult, error) {
		return h.store.QueueRemoteReply(ctx, store.RemoteReply{Msg: out, SenderSession: in.From.SessionID, Parent: parent.LocalID, Text: text, Now: at,
			Sealer: h.peerSealer(ctx)})
	}}
}

// workspaceRoute is a message naming its workspace: new, or answering a
// message imported from that same workspace, never another.
func (h *Hub) workspaceRoute(ctx context.Context, in Inbound) (remoteRoute, *routingError) {
	contact, err := h.store.ResolveWorkspace(ctx, in.Msg.Workspace)
	if err != nil {
		return remoteRoute{}, h.workspaceError(ctx, wrongName{in.From.ID, in.Msg.Workspace, err})
	}
	if in.Msg.InReplyTo == "" {
		return remoteRoute{contact, func(ctx context.Context, out protocol.Message, text string, at time.Time) (store.RemoteReplyResult, error) {
			return h.store.QueueWorkspaceSend(ctx, store.WorkspaceSend{Msg: out, SenderSession: in.From.SessionID, Contact: contact, Text: text,
				Review: wireAsk(in.Msg.ReviewAsk), Supersedes: askSupersedes(in.Msg.ReviewAsk), Now: at, Sealer: h.peerSealer(ctx)})
		}}, nil
	}
	parent, rerr := h.workspaceParent(ctx, contact, in.Msg.InReplyTo)
	if rerr != nil {
		return remoteRoute{}, rerr
	}
	return h.replyRoute(in, parent), nil
}

// workspaceParent is the message from that workspace a reply answers. A
// review notice's ID stands for the request it announced (#259); one that
// names none there says how to answer.
func (h *Hub) workspaceParent(ctx context.Context, contact, inReplyTo string) (store.RemoteImport, *routingError) {
	parent, found, err := h.store.RemoteParent(ctx, inReplyTo)
	if unknownNotice(inReplyTo, found, err) {
		return h.noticeParent(ctx, contact, strings.TrimPrefix(inReplyTo, reviewNoticePrefix))
	}
	return parent, fromWorkspace(parent, contact, found, err)
}

// unknownNotice: the ID names no import, and reads as a review notice's.
func unknownNotice(inReplyTo string, found bool, err error) bool {
	if err != nil || found {
		return false
	}
	return strings.HasPrefix(inReplyTo, reviewNoticePrefix)
}

// noticeParent is the request a review notice stands for, in that workspace.
func (h *Hub) noticeParent(ctx context.Context, contact, reviewID string) (store.RemoteImport, *routingError) {
	parent, found, err := h.store.NoticeReview(ctx, reviewID)
	if err == nil && !found {
		return parent, errReviewNotice
	}
	return parent, fromWorkspace(parent, contact, found, err)
}

// fromWorkspace refuses a parent that was not found, or came from another
// workspace.
func fromWorkspace(parent store.RemoteImport, contact string, found bool, err error) *routingError {
	if err != nil {
		return errReplyLookup
	}
	if !found || parent.Contact != contact {
		return errOtherWorkspace
	}
	return nil
}

// errReplyLookup: the parent couldn't be looked up, which says nothing
// about the caller's message_id.
var errReplyLookup = &routingError{protocol.ErrInternal, "paired reply target unavailable"}

// errOtherWorkspace: the reply's parent isn't a message received from the
// workspace it is addressed to. The frame is well formed; its target isn't.
var errOtherWorkspace = &routingError{protocol.ErrInvalidReply,
	"with workspace, in_reply_to must be the message_id of a message received from that workspace, as it arrived here"}

// errReviewNotice answers a reply to a review notice that stands for no
// request of that workspace: the review is answered through its
// lifecycle, whose outcomes go back on their own.
var errReviewNotice = &routingError{protocol.ErrMalformedFrame,
	"a synthetic review notice is not a chat reply target; use its review_id with accept_review, decline_review or submit_review; review outcomes are queued to the requester"}

// sendRemote queues the message by its route, then confirms it and wakes
// the link.
func (h *Hub) sendRemote(ctx context.Context, clients map[string]*Client, in Inbound, route remoteRoute) *routingError {
	text, ok := remoteText(in.Msg)
	if !ok {
		return &routingError{protocol.ErrMalformedFrame, "a message to a paired workspace carries a text payload"}
	}
	ts := time.Now().UTC()
	out := in.Msg
	out.Seq, out.TS, out.From, out.SessionID, out.Origin = h.seq+1, &ts, in.From.ID, in.From.SessionID, protocol.OriginAgent
	result, err := route.queue(ctx, out, text, ts)
	if err != nil {
		rerr := remoteReplyError(err)
		if rerr.code == protocol.ErrInternal {
			h.log.Warn("message to a paired workspace not queued", "from", in.From.ID, "message_id", out.MessageID, "err", err)
		}
		return rerr
	}
	if out.ExpectedBy != nil {
		h.armRequestDeadline(ctx)
	}
	if result.Repeated {
		out.Seq, out.Repeated = result.Seq, true
	} else {
		h.seq++
	}
	if out.AckRequested {
		h.enqueue(clients, in.From, protocol.Message{Type: protocol.TypeAck, MessageID: out.MessageID, Stage: protocol.StageAccepted,
			Seq: out.Seq, Durable: out.Durable, Repeated: out.Repeated, ReviewAdvisories: result.Advisories, ContactHeld: h.heldFor(ctx, route.contact),
			RoomUnlisted: h.roomUnlisted(ctx, in.From.ID, result.Row), Untagged: result.Untagged})
	}
	h.SyncMessages(route.contact)
	h.MessagesChanged(route.contact)
	return nil
}

// roomUnlisted: the queued row goes to a room of its contact's, as a post
// or as the answer to a copy, that as last told doesn't list agent (#748).
// Advice on the accepted stage: it is queued either way, and the host
// decides.
func (h *Hub) roomUnlisted(ctx context.Context, agent string, row messaging.Row) bool {
	if row.Room == "" || len(row.To) > 0 {
		return false
	}
	unlisted, err := h.store.RoomUnlisted(ctx, row.Contact, row.Room, agent)
	if err != nil {
		h.log.Warn("room membership unreadable", "err", err)
	}
	return unlisted
}

// payloadText is a {"text": …} payload's text.
func payloadText(payload json.RawMessage) (string, bool) {
	var p struct {
		Text *string `json:"text"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.Text == nil {
		return "", false
	}
	return *p.Text, true
}

// remoteReplyErrors are the refusals of a reply the agent can act on.
var remoteReplyErrors = []struct {
	err    error
	code   string
	detail string
}{
	{messaging.ErrNotRecipient, protocol.ErrMalformedFrame, "a reply to a paired workspace's message comes from one of its recipients and goes to its sender"},
	{store.ErrRequestDeadlineRange, protocol.ErrMalformedFrame, store.ErrRequestDeadlineRange.Error()},
	{store.ErrNoImport, protocol.ErrMalformedFrame, "in_reply_to names no message from a paired workspace"},
	{store.ErrOutcomeNotice, protocol.ErrMalformedFrame, "a refusal notice is not a chat reply target; send a new message to that workspace"},
	{messaging.ErrNotShared, protocol.ErrRecipientUnavailable, "this agent is not shared with that workspace"},
	{messaging.ErrUnknownContact, protocol.ErrRecipientUnavailable, "that workspace is no longer a confirmed contact"},
	{messaging.ErrOutboxFull, protocol.ErrInboxFull, "too many messages to that workspace are waiting to leave"},
	{messaging.ErrInvalid, protocol.ErrMalformedFrame, "a message to a paired workspace has a printable ID up to 128 bytes, 1 to 16 KiB of text and at most 8 valid file references, none on a review request"},
	{store.ErrRefsUnsupported, protocol.ErrRefsUnsupported, refsUnsupportedDetail},
	{messaging.ErrConflict, protocol.ErrDuplicateMessage, "message ID already used for another message to that workspace"},
	{store.ErrDuplicateMessage, protocol.ErrDuplicateMessage, store.ErrDuplicateMessage.Error()},
	{store.ErrTagWithoutRoom, protocol.ErrInvalidMention, "mentions go with a post to a room"},
	{store.ErrNotSupersedable, protocol.ErrNotSupersedable, store.ErrNotSupersedable.Error()},
	{store.ErrAsksFull, protocol.ErrInboxFull, fmt.Sprintf("too many review requests are unfinished: at most %d from one agent to one workspace, %d from this workspace to it and %d in all; "+
		"reviews_asked lists yours, and your operator can end one with /review cancel", store.AsksOutPerRequester, store.AsksOutPerContact, store.AsksOutTotal)},
	{store.ErrPeerTooOld, protocol.ErrRecipientUnavailable, "that workspace runs a pairtask too old for this message, so it isn't sent: it needs an update; " +
		"a review request needs a newer version than a plain message, which may still arrive"},
	{store.ErrNotSigned, protocol.ErrUnsignedRefused, store.ErrNotSigned.Error()},
}

func remoteReplyError(err error) *routingError {
	for _, e := range remoteReplyErrors {
		if errors.Is(err, e.err) {
			return &routingError{e.code, e.detail}
		}
	}
	return &routingError{protocol.ErrInternal, "reply not queued"}
}

// remoteText is what a message to a paired workspace says: its text, or
// for a review request without one, what it asks.
func remoteText(msg protocol.Message) (string, bool) {
	text, ok := payloadText(msg.Payload)
	if ok || msg.ReviewAsk == nil {
		return text, ok
	}
	a := msg.ReviewAsk
	return "Review request: " + a.Repository + "#" + a.Change, true
}

// wireAsk is a review request as it travels, or nil for a message.
func wireAsk(a *protocol.ReviewAsk) *messaging.ReviewAsk {
	return protocol.WireReviewAsk(a)
}
