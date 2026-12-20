package chat

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Opening a broken connection's conversation is a reason to try an
// earlier round (#637). Leave short waits to the broker and never let
// switching tabs repeatedly turn into an unbounded series of dials.
const (
	kindContactRetry = "retry on open"
	retryInterval    = time.Minute
)

func (m *Model) retryOnOpen(contact string, t *contactThread) tea.Cmd {
	if m.contacts.opened != contact {
		return nil
	}
	m.contacts.opened = ""
	now := m.opts.Now()
	c, _ := m.contact(contact)
	if now.Before(t.retryAfter) || !retryDue(c, now) {
		return nil
	}
	if m.checkInProgress(contact) {
		return nil
	}
	t.retryAfter = now.Add(retryInterval)
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: contact}
	return m.request(kindContactRetry, msg, contact)
}

func (m *Model) checkInProgress(contact string) bool {
	return m.contacts.check.contact == contact || m.requested(kindContactCheck, contact) || m.requested(kindContactRetry, contact)
}

func retryDue(c protocol.PairingContactView, now time.Time) bool {
	if c.State != protocol.LinkUnreachable || pausedHere(c) {
		return false
	}
	if stateOf(c).word != wordSyncCut {
		return false
	}
	return scheduledRetry(c.Summary.Sync).After(now.Add(retryInterval))
}

// Only the side that opens sessions has a retry schedule of its own.
func scheduledRetry(s protocol.ContactSyncView) time.Time {
	if s.Dials && s.NextAt != nil {
		return *s.NextAt
	}
	return time.Time{}
}

// The reply says only whether a round was requested. A live link announces
// itself. Read the schedule once after the round as a failure can be quiet.
func (m *Model) contactRetryResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if resp.Type != protocol.TypeOperatorContactResult || resp.ContactSync == nil {
		return nil
	}
	if !resp.ContactSync.Requested {
		return nil
	}
	tick := retrySchedule{contact: req.ids[0], gen: m.gen}
	return tea.Tick(checkBudget, func(time.Time) tea.Msg { return tick })
}

type retrySchedule struct {
	contact string
	gen     uint64
}

func (m *Model) readRetrySchedule(tick retrySchedule) tea.Cmd {
	if !m.ready() || tick.gen != m.gen {
		return nil
	}
	if m.conv.selected != contactKey(tick.contact) {
		return nil
	}
	return m.pairingChanged()
}

func retryTime(s protocol.ContactSyncView) string {
	next := scheduledRetry(s)
	if !next.After(time.Now()) {
		return ""
	}
	return " · retry at " + next.Local().Format("15:04")
}
