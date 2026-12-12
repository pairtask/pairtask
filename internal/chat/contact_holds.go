package chat

import (
	"strconv"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Held messages, either way (#511): when a paired workspace's full inbox
// starts holding this side's messages, or this side starts refusing its
// messages because the inbox here from it is full, the status line says
// so once per hold, and its ⇄ tab carries a dot while a hold is on. Each
// hold is named by its start, as the broker reports it in the pairing
// snapshot (which it reads again when a hold starts or ends) and on the
// contact's page.

const heldDot = " •"

// contactHolds is each contact's holds as last read: the start of the one
// holding this side's messages, and of the one refusing theirs; "" for
// none.
type contactHolds struct {
	out, in string
}

// on: a hold is on, either way.
func (h contactHolds) on() bool { return h.out != "" || h.in != "" }

// holdsOf names the holds reported.
func holdsOf(held *protocol.HeldView, from *protocol.HeldFromView) contactHolds {
	var h contactHolds
	if held != nil && held.Queued > 0 {
		h.out = held.Since.String()
	}
	if from != nil {
		h.in = from.Since.String()
	}
	return h
}

// snapshotHolds notes every listed contact's holds; a broker that reports
// none leaves them as they were.
func (m *Model) snapshotHolds(snapshot *protocol.PairingSnapshot) {
	m.nextWait = time.Time{}
	for _, c := range snapshot.Contacts {
		if c.Summary != nil {
			before := m.status
			m.noteHolds(c.IdentityKey, c.Summary.Held, c.Summary.HeldFrom)
			m.sayAlso(m.status != before, m.noteWaiting(c))
		}
	}
}

// noteHolds keeps the contact's holds, and says in the status line each
// one that started since the last read.
func (m *Model) noteHolds(contact string, held *protocol.HeldView, from *protocol.HeldFromView) {
	if m.holds == nil {
		m.holds = map[string]contactHolds{}
	}
	was, now := m.holds[contact], holdsOf(held, from)
	m.holds[contact] = now
	name := safe(m.contactTitle(contactKey(contact)))
	var told []string
	if now.in != "" && now.in != was.in {
		told = append(told, "Inbox from "+name+" is full: its new messages are held until you read some")
	}
	if now.out != "" && now.out != was.out {
		told = append(told, name+"'s inbox is full: "+heldCount(held.Queued)+" since "+held.Since.Local().Format("15:04"))
	}
	if len(told) > 0 {
		m.status = strings.Join(told, "; ") // both at once: both said, the one only this side can end first
	}
}

// heldCount says how many of this side's messages wait.
func heldCount(n int) string {
	if n == 1 {
		return "1 of your messages waits"
	}
	return strconv.Itoa(n) + " of your messages wait"
}

// heldTab is the dot on a contact's tab while a hold is on, either way.
func (m *Model) heldTab(contact string) string {
	if !m.holds[contact].on() && m.waits[contact] == "" {
		return ""
	}
	return heldDot
}
