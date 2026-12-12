package chat

import (
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Messages that wait to leave (#437): once this side's oldest queued
// message to a paired workspace has waited waitTold, the status line says
// so once, with why as far as this side knows, and its ⇄ tab carries the
// dot until they leave. Delivery stays unconfirmed until then.

// waitTold is how long a message waits before it is said.
const waitTold = 2 * time.Minute

// noteWaiting is what to say, once per wait, when c's messages from here
// have waited waitTold; "" otherwise. A wait that ended is forgotten.
func (m *Model) noteWaiting(c protocol.PairingContactView) string {
	w := c.Summary.Waiting
	if w == nil || c.UnpairedAt != nil {
		delete(m.waits, c.IdentityKey)
		return ""
	}
	stamp := w.Since.String()
	if due := w.Since.Add(waitTold); m.opts.Now().Before(due) {
		m.noteDue(due)
		return ""
	}
	if m.waits[c.IdentityKey] == stamp {
		return ""
	}
	if m.waits == nil {
		m.waits = map[string]string{}
	}
	m.waits[c.IdentityKey] = stamp
	return waitingCount(w.Queued) + " to " + safe(m.contactTitle(contactKey(c.IdentityKey))) + " since " +
		w.Since.Local().Format("15:04") + ", delivery unconfirmed: " + safe(protocol.WaitingReason(c))
}

// noteDue keeps due if it is the earliest wait to say.
func (m *Model) noteDue(due time.Time) {
	if m.nextWait.IsZero() || due.Before(m.nextWait) {
		m.nextWait = due
	}
}

// waitCheck is the timer for the next wait to say: nothing else may read
// the pairings again by then, as a failed sync tells the chat nothing.
type waitCheck struct{ due time.Time }

// waitRetry is how soon a check whose time has passed tries again: the
// read it asked for failed, or nothing newer came.
const waitRetry = 30 * time.Second

// armWaitCheck starts the timer for the next wait, unless one for it or
// an earlier one runs. A time already past waits waitRetry, so a failing
// read is never asked for in a loop.
func (m *Model) armWaitCheck() tea.Cmd {
	now := m.opts.Now()
	due := m.nextWait
	if due.IsZero() || m.waitArmedBy(due, now) {
		return nil
	}
	if due.Before(now) {
		due = now.Add(waitRetry)
	} else {
		due = due.Add(time.Second)
	}
	m.waitDue = due
	return tea.Tick(due.Sub(now), func(time.Time) tea.Msg { return waitCheck{due} })
}

// waitArmedBy: a timer runs that fires by due.
func (m *Model) waitArmedBy(due, now time.Time) bool {
	return !m.waitDue.IsZero() && m.waitDue.After(now) && !m.waitDue.After(due.Add(time.Second))
}

// waitChanged follows a message change to a contact whose page isn't read
// (#437): one already said to wait is read again at once, as its messages
// may have left; otherwise a message queued now is looked at once it
// could have waited waitTold. No read is asked for meanwhile.
func (m *Model) waitChanged(contact string) tea.Cmd {
	if m.waits[contact] != "" {
		return m.pairingChanged()
	}
	m.noteDue(m.opts.Now().Add(waitTold))
	return m.armWaitCheck()
}

// unloaded: no page of the thread was read yet, so a change to it reads
// nothing of what waits.
func (t *contactThread) unloaded() bool { return t == nil || !t.loaded }

// notePageWaiting is what a page of contact's messages says of what waits,
// as the pairing snapshot would, with the contact as last listed.
func (m *Model) notePageWaiting(contact string, page *protocol.ContactMessagePage) string {
	c, _ := m.contact(contact)
	c.IdentityKey = contact
	c.Summary = &protocol.PairingContactSummary{Sync: page.Sync, Held: page.Held, Waiting: page.Waiting}
	return m.noteWaiting(c)
}

// onWaitCheck reads the pairings again when the wait it was set for came.
func (m *Model) onWaitCheck(c waitCheck) tea.Cmd {
	if !c.due.Equal(m.waitDue) {
		return nil
	}
	m.waitDue = time.Time{}
	return m.pairingChanged()
}

// sayAlso puts said on the status line: after what the same read just said
// there (a hold that started), else in its place.
func (m *Model) sayAlso(justSaid bool, said string) {
	switch {
	case said == "":
	case justSaid:
		m.status += "; " + said
	default:
		m.status = said
	}
}

// waitingCount says how many of this side's messages wait.
func waitingCount(n int) string {
	if n == 1 {
		return "1 of your messages has waited"
	}
	return strconv.Itoa(n) + " of your messages have waited"
}
