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

// connectionCheck is the check under way: the sync state when the broker
// was asked, which an answer or a failure moves on from.
type connectionCheck struct {
	gen      int
	contact  string
	before   protocol.ContactSyncView
	deadline time.Time
}

// connectionCheckTick looks at a check again; a newer check drops it.
type connectionCheckTick struct{ gen int }

// checkCommand is /pair check, for the contact whose tab is open.
func (m *Model) checkCommand(fields pairWords) tea.Cmd {
	key := m.conv.selected
	if !key.isContact() {
		m.status = "open the workspace's ⇄ tab, then /pair " + fields[0]
		return nil
	}
	if c, ok := m.contact(key.contact); ok && pausedHere(c) {
		m.status = "paused by you: /pair resume, then /pair " + fields[0]
		return nil
	}
	m.contacts.check.gen++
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
	m.contacts.check = connectionCheck{gen: m.contacts.check.gen, contact: req.ids[0], before: *resp.ContactSync,
		deadline: time.Now().Add(checkBudget)}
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

// reached: a session completed since the broker was asked.
func (c connectionCheck) reached(now protocol.ContactSyncView) bool {
	if now.LastSuccess == nil {
		return false
	}
	return c.before.LastSuccess == nil || now.LastSuccess.After(*c.before.LastSuccess)
}

// checkWords are the check's answer, for the status line.
func (m *Model) checkWords(check connectionCheck, t *contactThread) string {
	name := m.contactLabelOf(contactKey(check.contact))
	if check.reached(t.sync) {
		return name + " answered · " + sharesWords(t) + " · " + grantsWords(t.grants)
	}
	return name + " didn't answer: " + check.problem(t.sync)
}

// problem is why the check got no answer.
func (c connectionCheck) problem(now protocol.ContactSyncView) string {
	switch {
	case now.Failures > c.before.Failures && now.LastFailure != "":
		return safe(now.LastFailure)
	case !now.Dials:
		return "it connects to this workspace, not the other way, and didn't within " + checkBudget.String()
	}
	return "nothing within " + checkBudget.String()
}

// sharesWords are the agents the workspace shares with this one.
func sharesWords(t *contactThread) string {
	if len(t.directory) == 0 {
		return "shares no agents"
	}
	return "shares @" + safe(strings.Join(t.directory, " @"))
}

// grantsWords are what the workspace may ask of agents here.
func grantsWords(grants []protocol.ReviewGrantView) string {
	if len(grants) == 0 {
		return "may ask for no reviews"
	}
	words := make([]string, 0, len(grants))
	for _, g := range grants {
		words = append(words, g.Agent+" "+g.Mode)
	}
	return "may ask for reviews: " + safe(strings.Join(words, ", "))
}
