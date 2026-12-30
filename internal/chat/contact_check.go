package chat

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// /pair check in a ⇄ tab (Siamion, 2026-12-10): ask that workspace for a
// session now and say whether it answered, with what it shares and what
// it may ask of agents here, read again. It changes nothing: no share,
// grant, route or pairing. The status line has the answer.

const (
	pairCheck        = "check"
	kindContactCheck = "contact check"
)

// checkBudget is how long a check waits for an answer, and checkEvery how
// often it looks.
const (
	checkBudget = 12 * time.Second
	checkEvery  = time.Second
)

// connectionCheck is the check under way: when it was asked for, and the
// sync state the broker then had, which an answer or a failure moves on
// from.
type connectionCheck struct {
	gen      int
	contact  string
	asked    time.Time
	before   protocol.ContactSyncView
	deadline time.Time
}

// connectionCheckTick looks at a check again; a newer check drops it.
type connectionCheckTick struct{ gen int }

// drop gives up the check under way: after a disconnect, what is heard
// later isn't its answer.
func (c *connectionCheck) drop() {
	*c = connectionCheck{gen: c.gen + 1}
}

// checkCommand is /pair check, for the contact whose tab is open, or the
// machine NAME names (#673).
func (m *Model) checkCommand(fields pairWords) tea.Cmd {
	key, problem := m.checkTarget(fields)
	if problem != "" {
		m.status = problem
		return nil
	}
	if c, ok := m.contact(key.contact); ok && pausedHere(c) {
		m.status = "paused by you: /pair resume, then /pair " + fields[0]
		return nil
	}
	m.contacts.check = connectionCheck{gen: m.contacts.check.gen + 1, asked: time.Now()}
	m.status = "checking " + m.contactLabelOf(key) + "…"
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: key.contact}
	return m.request(kindContactCheck, msg, key.contact, strconv.Itoa(m.contacts.check.gen))
}

// contactCheckResult: the broker asked for a session. Only what happens
// after this answer is the check's.
func (m *Model) contactCheckResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if req.ids[1] != strconv.Itoa(m.contacts.check.gen) {
		return nil // a newer check replaced it
	}
	if resp.Type != protocol.TypeOperatorContactResult || resp.ContactSync == nil {
		m.status = "not checked: " + refusalReason(resp)
		return nil
	}
	check := &m.contacts.check
	check.contact, check.before, check.deadline = req.ids[0], *resp.ContactSync, time.Now().Add(checkBudget)
	return m.lookAgain()
}

// lookAgain reads the contact's newest page, with its sync state, and
// looks at it shortly.
func (m *Model) lookAgain() tea.Cmd {
	check := m.contacts.check
	tick := tea.Tick(checkEvery, func(time.Time) tea.Msg { return connectionCheckTick{check.gen} })
	return tea.Batch(m.refreshContact(check.contact, 0), tick)
}

// onCheckTick says how the check ended, or looks again.
func (m *Model) onCheckTick(tick connectionCheckTick) tea.Cmd {
	check := m.contacts.check
	if tick.gen != check.gen || check.contact == "" {
		return nil
	}
	t := m.contacts.thread(check.contact)
	if !check.ended(t.sync) && time.Now().Before(check.deadline) {
		return m.lookAgain()
	}
	m.contacts.check.contact = ""
	m.status = m.checkWords(check, t)
	return nil
}

// ended: the session asked for answered or failed.
func (c connectionCheck) ended(now protocol.ContactSyncView) bool {
	return c.reached(now) || now.Failures > c.before.Failures
}

// reached: a session completed since the check was asked for. An older
// broker may already count one that finished before its answer, so one
// later than the asking counts too.
func (c connectionCheck) reached(now protocol.ContactSyncView) bool {
	if now.LastSuccess == nil {
		return false
	}
	if c.before.LastSuccess == nil || now.LastSuccess.After(*c.before.LastSuccess) {
		return true
	}
	return now.LastSuccess.After(c.asked)
}

// checkWords are the check's answer, for the status line.
func (m *Model) checkWords(check connectionCheck, t *contactThread) string {
	name := m.contactLabelOf(contactKey(check.contact))
	if check.reached(t.sync) {
		return name + " answered · shares " + agentWords(t.directory) + " · you share " + agentWords(t.shared) + " · " + grantsWords(t.grants)
	}
	return name + check.problem(t.sync)
}

// problem is why the check got no answer. A side that doesn't open the
// sessions can't find out by itself, so it doesn't say the other is down.
func (c connectionCheck) problem(now protocol.ContactSyncView) string {
	switch {
	case now.Failures > c.before.Failures && now.LastFailure != "":
		return checkFailed(now)
	case !now.Dials:
		return " can't be checked from here now: it opens the connection, and hasn't yet"
	}
	return " didn't answer within " + checkBudget.String()
}

// agentWords are agents as @names, or "no agents".
func agentWords(agents []string) string {
	if len(agents) == 0 {
		return "no agents"
	}
	return "@" + safe(strings.Join(agents, " @"))
}

// grantsWords are what the workspace may ask of agents here.
func grantsWords(grants []protocol.ReviewGrantView) string {
	if len(grants) == 0 {
		return "may ask for no reviews"
	}
	words := make([]string, 0, len(grants))
	for _, g := range grants {
		words = append(words, grantWord(g))
	}
	return "may ask for reviews: " + safe(strings.Join(words, ", "))
}

// grantWord is one permission: "claude-1 auto +publish +formal".
func grantWord(g protocol.ReviewGrantView) string {
	word := g.Agent + " " + g.Mode
	if g.Publish {
		word += " +publish"
	}
	if g.Formal {
		word += " +formal"
	}
	return word
}

// checkTarget is the machine /pair check asks for: the one NAME names, or
// the open tab's.
func (m *Model) checkTarget(fields pairWords) (viewKey, string) {
	if len(fields) == 2 {
		contact := m.machineNamed(fields[1])
		if contact == "" {
			return viewKey{}, "no paired machine is called " + safe(fields[1]) + " (or two are): /pair check in its ⇄ tab"
		}
		return contactKey(contact), ""
	}
	if key := m.conv.selected; key.isContact() {
		return contactKey(key.contact), ""
	}
	return viewKey{}, "open the workspace's ⇄ tab, then /pair " + fields[0] + ", or /pair " + fields[0] + " NAME"
}

// checkFailed is how a check that failed ended: a relay without room says
// nothing about whether the contact answers.
func checkFailed(s protocol.ContactSyncView) string {
	if words := protocol.RelayWords(s.RelayRefusal); words != "" {
		return " couldn't be checked: " + words
	}
	return " didn't answer: " + safe(s.LastFailure)
}
