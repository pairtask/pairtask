package desktop

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Fresh inboxes: this node is the only side that dials, so between its own
// sessions (every 30 s while active, 5 min idle) nothing new reaches it, not
// even the agents a workspace just shared. check_inbox asks each workspace
// for a session first, then reads each conversation once that session
// completed a round or failed, within one budget for them all: what it shows
// is what they hold now, or it says it isn't.

const syncPoll = 100 * time.Millisecond

// syncBudget is how long a check_inbox waits for the sessions it asked
// for. A variable only so a test of what a read returns needn't wait out
// sessions its fixture can never have.
var syncBudget = 5 * time.Second

// pendingSync is one requested session: when it was asked for, the failures
// counted then, and why none could be asked for.
type pendingSync struct {
	at       time.Time
	failures int
	refused  string
}

// freshInbox requests a session with every contact, then reads each
// conversation as its session ends or the budget runs out.
func (n *Node) freshInbox(ctx context.Context, contacts []protocol.PairingContactView, sel inboxSelection) ([]Conversation, error) {
	marks, err := n.marks().of(sel.consumer)
	if err != nil {
		return nil, err
	}
	syncs := make([]pendingSync, len(contacts))
	for i, c := range contacts {
		syncs[i] = n.requestSync(ctx, c.IdentityKey)
	}
	r := inboxRead{n: n, sel: sel, marks: marks, deadline: time.Now().Add(syncBudget)}
	out := make([]Conversation, 0, len(contacts))
	for i, c := range contacts {
		conv, err := r.await(ctx, c, syncs[i])
		if err != nil {
			return nil, err
		}
		out = append(out, conv)
	}
	return n.shown(out, sel, marks)
}

// requestSync asks for a session with contact; a refusal (a paused or
// unpaired contact, or Pairtask off here) is kept as the reason, not an
// error.
func (n *Node) requestSync(ctx context.Context, contact string) pendingSync {
	p := pendingSync{at: time.Now()}
	if n.pausedSetting() {
		p.refused = pausedReason // nothing to wait for (#492)
		return p
	}
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: contact},
		protocol.TypeOperatorContactResult)
	switch {
	case err != nil:
		p.refused = err.Error()
	case out.ContactSync != nil:
		p.failures = out.ContactSync.Failures
	}
	return p
}

// inboxRead reads conversations as the selection asks, waiting for their
// sessions until one shared deadline. marks are the consumer's seen marks
// when the read began.
type inboxRead struct {
	n        *Node
	sel      inboxSelection
	marks    map[string]int64
	deadline time.Time
}

// settledRead is the conversation to return once its session settled: the
// newest page already read, or, for an incremental read, what is newer
// than the selection's cursor (the consumer's seen mark for new_only).
// That walk can be long, so it is done once, not while waiting.
func (r inboxRead) settledRead(ctx context.Context, c protocol.PairingContactView, newest Conversation) (Conversation, error) {
	if !r.sel.incremental() {
		return newest, nil
	}
	after := r.sel.after
	if r.sel.newOnly {
		after = r.marks[c.IdentityKey]
	}
	conv, _, err := r.n.continued(ctx, c, after, r.sel)
	return conv, err
}

// await reads the conversation with c until its session ended or the
// deadline passed, and says which.
func (r inboxRead) await(ctx context.Context, c protocol.PairingContactView, p pendingSync) (Conversation, error) {
	for {
		conv, sync, err := r.n.conversation(ctx, c, r.sel)
		if err != nil {
			return conv, err
		}
		done, fresh := p.outcome(sync)
		if r.settled(done, p) {
			conv, err = r.settledRead(ctx, c, conv)
			conv.Fresh, conv.SyncFailure = fresh, p.failure(sync, fresh)
			return conv, err
		}
		if err := sleep(ctx, syncPoll); err != nil {
			return conv, err
		}
	}
}

// settled: the session ended, none was asked for, or the time is up.
func (r inboxRead) settled(done bool, p pendingSync) bool {
	return done || p.refused != "" || !time.Now().Before(r.deadline)
}

// outcome reports whether the session asked for has ended, and whether it
// reached them: a round completed since the request (a live link's round
// counts), or a failure counted since.
func (p pendingSync) outcome(s protocol.ContactSyncView) (done, fresh bool) {
	if s.LastSuccess != nil && !s.LastSuccess.Before(p.at) {
		return true, true
	}
	return s.Failures > p.failures, false
}

// failure is why a conversation isn't fresh, or "".
func (p pendingSync) failure(s protocol.ContactSyncView, fresh bool) string {
	switch {
	case fresh:
		return ""
	case p.refused != "":
		return p.refused
	case s.Failures > p.failures && s.LastFailure != "":
		return s.LastFailure
	}
	return "no session with them finished within " + syncBudget.String()
}

// sleep waits d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
