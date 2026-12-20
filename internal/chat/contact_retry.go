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
	if c.State != protocol.LinkUnreachable || pausedHere(c) || stateOf(c).word != wordSyncCut {
		return false
	}
	s := c.Summary.Sync
	return s.Dials && s.NextAt != nil && s.NextAt.After(now.Add(retryInterval))
}

// The reply acknowledges a request, not a recovery. A live link announces
// itself. Read the schedule once after the round as a failure can be quiet.
func (m *Model) contactRetryResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if resp.Type != protocol.TypeOperatorContactResult || resp.ContactSync == nil || !resp.ContactSync.Requested {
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
	if m.ready() && tick.gen == m.gen && m.conv.selected == contactKey(tick.contact) {
		return m.pairingChanged()
	}
	return nil
}

func retryTime(s protocol.ContactSyncView) string {
	if !s.Dials || s.NextAt == nil || !s.NextAt.After(time.Now()) {
		return ""
	}
	return " · retry at " + s.NextAt.Local().Format("15:04")
}
