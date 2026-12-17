package desktop

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Incremental inbox reads. A session that polls shouldn't pay for the whole
// history on every call, nor have to remember what it already reported:
//
//   - after: only the messages newer than a cursor, oldest first, both
//     ways. A pure read.
//   - new_only: the received messages this consumer hasn't been shown,
//     oldest first, and its seen mark moves to the last one returned, so a
//     cut page leaves the rest for the next call. Nothing is marked read.
//   - incoming_only and seals shape what is returned and change nothing.
//
// A consumer is one reader of this node's inbox. Several sessions that
// share a node each name themselves, so one never hides messages from
// another.

// defaultConsumer reads for a session that doesn't name itself.
const defaultConsumer = "default"

var consumerName = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// inboxSelection is a checked InboxArgs.
type inboxSelection struct {
	limit        int
	after        int64
	newOnly      bool
	incomingOnly bool
	seals        bool
	consumer     string
}

// selection checks args: a cursor is 0 or more, after and new_only don't
// combine (a high after would skip unseen messages), and a consumer is a
// short lower-case name.
func selection(args InboxArgs) (inboxSelection, error) {
	consumer, err := consumerOf(args.Consumer)
	if err != nil {
		return inboxSelection{}, err
	}
	if args.After < 0 {
		return inboxSelection{}, errors.New("after is a cursor, 0 or more")
	}
	if args.After > 0 && args.NewOnly {
		return inboxSelection{}, errors.New("after and new_only don't combine: new_only continues from this consumer's seen mark")
	}
	limit := args.Limit
	if limit <= 0 {
		limit = inboxDefault
	}
	return inboxSelection{limit: min(limit, inboxMax), after: args.After, newOnly: args.NewOnly,
		incomingOnly: args.IncomingOnly || args.NewOnly, seals: args.Seals, consumer: consumer}, nil
}

// consumerOf is the consumer named, or the default one.
func consumerOf(name string) (string, error) {
	if name == "" {
		return defaultConsumer, nil
	}
	if !consumerName.MatchString(name) {
		return "", errors.New("consumer is 1 to 64 of a-z, 0-9 and -")
	}
	return name, nil
}

// incremental: the read continues from a cursor, oldest first.
func (s inboxSelection) incremental() bool { return s.after > 0 || s.newOnly }

// wants reports whether m is of a direction the selection returns.
func (s inboxSelection) wants(m protocol.ContactMessageView) bool {
	return !s.incomingOnly || m.Direction == "in"
}

// contactPage is one page of the history with contact, the newest when
// before is 0.
func (n *Node) contactPage(ctx context.Context, contact string, before int64) (*protocol.ContactMessagePage, error) {
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList,
		ContactKey: contact, ContactBefore: before}, protocol.TypeOperatorContactResult)
	if err != nil || out.ContactPage == nil {
		return nil, errors.Join(err, missing(out.ContactPage == nil))
	}
	return out.ContactPage, nil
}

// newerWalk gathers the messages with a workspace that the selection
// wants and whose cursor is above after, holding on to the oldest keep of
// them. It pages forward from the cursor (#425), oldest first, so an
// incremental read is one page whatever the backlog; a backlog is read
// from its start, never skipped. Ordering is the stored row order, never a
// timestamp.
type newerWalk struct {
	after  int64
	sel    inboxSelection
	keep   int
	first  bool                          // stop at the first wanted one: is there any?
	rows   []protocol.ContactMessageView // oldest first
	newest *protocol.ContactMessagePage  // a page read, for the contact's state
}

// walk reads the history with contact above the cursor: forward from it,
// or, from a broker that doesn't page forward (it ignored contact_after
// and answered its newest page), back from the newest the safe way.
func (w *newerWalk) walk(ctx context.Context, n *Node, contact string) error {
	page, err := n.contactPageAfter(ctx, contact, w.after)
	if err != nil {
		return err
	}
	if page.PagedAfter == nil || *page.PagedAfter != w.after {
		return w.back(ctx, n, contact)
	}
	return w.forward(ctx, n, contact, page)
}

// forward walks on from page, the first above the cursor. Each page is
// newer than the one before, so the walk ends.
func (w *newerWalk) forward(ctx context.Context, n *Node, contact string, page *protocol.ContactMessagePage) error {
	after := w.after
	for {
		next := w.takeForward(page, after)
		if w.enough() || !page.More {
			return nil
		}
		if next <= after {
			return nil // a page that moved nothing: never loop
		}
		after = next
		var err error
		if page, err = n.contactPageAfter(ctx, contact, after); err != nil {
			return err
		}
	}
}

// enough: the walk holds all it was asked for.
func (w *newerWalk) enough() bool {
	return len(w.rows) >= w.keep || (w.first && len(w.rows) > 0)
}

// takeForward keeps page's wanted messages above after, oldest first, and
// answers the newest cursor the page reached.
func (w *newerWalk) takeForward(page *protocol.ContactMessagePage, after int64) int64 {
	if w.newest == nil {
		w.newest = page
	}
	reached := after
	for _, m := range slices.Backward(page.Messages) { // a page is newest first
		reached = max(reached, m.Cursor)
		if w.wanted(m) {
			w.rows = append(w.rows, m)
		}
	}
	return reached
}

// wanted: m is above the cursor, of a kind the selection returns, and
// the walk still has room for it.
func (w *newerWalk) wanted(m protocol.ContactMessageView) bool {
	if len(w.rows) >= w.keep {
		return false
	}
	return m.Cursor > w.after && w.sel.wants(m)
}

// contactPageAfter is the page of the oldest messages with contact above
// the cursor (#425).
func (n *Node) contactPageAfter(ctx context.Context, contact string, after int64) (*protocol.ContactMessagePage, error) {
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList,
		ContactKey: contact, ContactAfter: &after}, protocol.TypeOperatorContactResult)
	if err != nil || out.ContactPage == nil {
		return nil, errors.Join(err, missing(out.ContactPage == nil))
	}
	return out.ContactPage, nil
}

// continued is the conversation with c from a cursor on: the oldest
// messages above it, at most the limit, and the cursor to continue from.
func (n *Node) continued(ctx context.Context, c protocol.PairingContactView, after int64, sel inboxSelection) (Conversation, protocol.ContactSyncView, error) {
	walk := newerWalk{after: after, sel: sel, keep: sel.limit + 1}
	if err := walk.walk(ctx, n, c.IdentityKey); err != nil {
		return Conversation{}, protocol.ContactSyncView{}, err
	}
	rows, page := walk.rows, walk.newest
	conv := Conversation{Contact: c.IdentityKey, Name: contactName(c), Directory: page.Directory, Shared: page.Shared,
		Messages: rows, Next: after}
	conv.inboxState(page)
	n.setConversationUnread(ctx, &conv, page)
	if len(conv.Messages) > sel.limit {
		conv.Messages, conv.More = conv.Messages[:sel.limit], true
	}
	if k := len(conv.Messages); k > 0 {
		conv.Next = conv.Messages[k-1].Cursor
	}
	return conv, page.Sync, nil
}

// shown finishes a read for its consumer once every conversation was
// read: a new_only read moves the seen marks to the last message each
// conversation returns, all of them in one durable step, so a read that
// failed part-way has shown nothing and consumed nothing. Then each
// conversation is presented, and a new_only one with nothing new and
// nothing to report is dropped.
func (n *Node) shown(convs []Conversation, sel inboxSelection, marks map[string]int64) ([]Conversation, error) {
	at, err := n.marks().advance(sel.consumer, moves(convs, sel))
	if err != nil {
		return nil, err
	}
	out := make([]Conversation, 0, len(convs))
	for _, conv := range convs {
		conv.Seen = max(marks[conv.Contact], at[conv.Contact])
		if n.present(&conv, sel) {
			out = append(out, conv)
		}
	}
	return out, nil
}

// present shapes one conversation for its consumer: seals are left out
// unless asked for, and a sync failure already reported isn't repeated.
// It says whether the conversation is worth returning: a new_only poll
// with nothing new still returns one whose inbox is nearly full, or whose
// inbox holds this node's messages off, every time (#511).
func (n *Node) present(conv *Conversation, sel inboxSelection) bool {
	if !sel.seals {
		conv.Messages = withoutSeals(conv.Messages)
	}
	conv.SyncFailure = n.told.changed(sel.consumer, conv.Contact, conv.SyncFailure)
	if !sel.newOnly {
		return true
	}
	return len(conv.Messages) > 0 || conv.SyncFailure != "" || conv.Warning != "" || conv.Held != nil
}

// moves is where a new_only read takes the seen marks: for each
// conversation that returns messages, the cursor of the last one.
func moves(convs []Conversation, sel inboxSelection) map[string]int64 {
	moved := map[string]int64{}
	if !sel.newOnly {
		return moved
	}
	for _, conv := range convs {
		if len(conv.Messages) > 0 {
			moved[conv.Contact] = conv.Next
		}
	}
	return moved
}

// withoutSeals is a copy of messages without their seals: about a
// kilobyte each that a reader of the text has no use for.
func withoutSeals(messages []protocol.ContactMessageView) []protocol.ContactMessageView {
	out := slices.Clone(messages)
	for i := range out {
		out[i].Seal = ""
	}
	return out
}

func (n *Node) marks() seenMarks { return seenMarks{dir: n.cfg.Dir} }

// syncNotices remembers, per consumer and workspace, the sync failure last
// reported by this copy, so an idle workspace says it once.
type syncNotices struct {
	mu   sync.Mutex
	last map[string]string
}

// changed is failure when it differs from the one last reported to
// consumer for contact, else "". A read that was fresh clears it, so the
// next failure is reported again.
func (s *syncNotices) changed(consumer, contact, failure string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := consumer + "\x00" + contact
	if s.last[key] == failure {
		return ""
	}
	if s.last == nil {
		s.last = map[string]string{}
	}
	s.last[key] = failure
	return failure
}

// WaitArgs are wait_inbox's arguments.
type WaitArgs struct {
	From           string `json:"from,omitempty" jsonschema:"One paired workspace, by name or identity key; every one if empty"`
	Consumer       string `json:"consumer,omitempty" jsonschema:"The reader whose seen mark decides what is new; the same name it gives check_inbox"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"How long to wait, 1 to 300 seconds; default 60"`
}

// WaitResult is wait_inbox's answer.
type WaitResult struct {
	Ready    bool     `json:"ready"`
	Contacts []string `json:"contacts"` // the workspaces with received messages this consumer hasn't seen
	// Undelivered is messages from here that have waited a while to leave,
	// newly for this consumer: it returns for those too (#437).
	Undelivered []UndeliveredView `json:"undelivered,omitempty"`
}

const (
	waitDefault = 60 * time.Second
	waitMax     = 300 * time.Second
	// waitPoll is how soon a waiting call notices a message; waitSync how
	// often it asks the workspaces for a session meanwhile, since nothing
	// arrives between this node's own dials.
	waitPoll = 2 * time.Second
	waitSync = 30 * time.Second
)

// waitInbox returns once a received message the consumer hasn't seen
// exists, or when the time is up. It is bounded polling of this node's own
// store: no seen mark moves, nothing is marked read, and a cancelled call
// ends at once.
func (n *Node) waitInbox(ctx context.Context, args WaitArgs) (WaitResult, error) {
	consumer, err := consumerOf(args.Consumer)
	if err != nil {
		return WaitResult{}, err
	}
	timeout, err := waitTimeout(args.TimeoutSeconds)
	if err != nil {
		return WaitResult{}, err
	}
	contacts, err := n.inboxContacts(ctx, args.From)
	if err != nil {
		return WaitResult{}, err
	}
	w := inboxWait{n: n, consumer: consumer, contacts: contacts, deadline: time.Now().Add(timeout)}
	return w.run(ctx)
}

func waitTimeout(seconds int) (time.Duration, error) {
	if seconds == 0 {
		return waitDefault, nil
	}
	if d := time.Duration(seconds) * time.Second; d > 0 && d <= waitMax {
		return d, nil
	}
	return 0, errors.New("timeout_seconds is 1 to 300")
}

// inboxWait is one waiting call.
type inboxWait struct {
	n        *Node
	consumer string
	contacts []protocol.PairingContactView
	deadline time.Time
	synced   time.Time
}

func (w *inboxWait) run(ctx context.Context) (WaitResult, error) {
	for {
		w.sync(ctx)
		unseen, err := w.unseen(ctx)
		if err != nil {
			return WaitResult{}, err
		}
		out := WaitResult{Ready: len(unseen) > 0, Contacts: unseen, Undelivered: w.undelivered(ctx)}
		left := w.nextPoll(time.Now())
		if out.answers() || left <= 0 {
			return out, nil
		}
		if err := sleep(ctx, left); err != nil {
			return WaitResult{}, err
		}
	}
}

// nextPoll caps the sleep at the time remaining, even on the first poll.
func (w *inboxWait) nextPoll(now time.Time) time.Duration {
	return min(waitPoll, w.deadline.Sub(now))
}

// sync asks each workspace for a session, at most every waitSync.
func (w *inboxWait) sync(ctx context.Context) {
	if time.Since(w.synced) < waitSync {
		return
	}
	w.synced = time.Now()
	for _, c := range w.contacts {
		w.n.requestSync(ctx, c.IdentityKey)
	}
}

// answers: there is something to return before the timeout.
func (r WaitResult) answers() bool { return r.Ready || len(r.Undelivered) > 0 }

// undelivered is what of this node's waiting messages to the workspaces
// waited for is new to the consumer; none when the pairings can't be read.
func (w *inboxWait) undelivered(ctx context.Context) []UndeliveredView {
	snap, err := w.n.pairing(ctx)
	if err != nil {
		return nil
	}
	watched := map[string]bool{}
	for _, c := range w.contacts {
		watched[c.IdentityKey] = true
	}
	contacts := slices.DeleteFunc(snap.Contacts, func(c protocol.PairingContactView) bool { return !watched[c.IdentityKey] })
	return w.n.newlyUndelivered(w.consumer, contacts, undelivered(contacts, time.Now()))
}

// unseen is the workspaces with a received message above the consumer's
// seen mark, never nil.
func (w *inboxWait) unseen(ctx context.Context) ([]string, error) {
	marks, err := w.n.marks().of(w.consumer)
	if err != nil {
		return nil, err
	}
	found := []string{}
	for _, c := range w.contacts {
		walk := newerWalk{after: marks[c.IdentityKey], sel: inboxSelection{incomingOnly: true}, keep: 1, first: true}
		if err := walk.walk(ctx, w.n, c.IdentityKey); err != nil {
			return nil, err
		}
		if len(walk.rows) > 0 {
			found = append(found, c.IdentityKey)
		}
	}
	return found, nil
}
