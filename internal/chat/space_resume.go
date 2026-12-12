package chat

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A link its spaces hold paused while their Pairbooks can't be reached
// (#608) resumes by itself; /pair resume in its tab tries now, reading the
// spaces' maps again, and says how that went. The operator's own pause
// comes first: /pair resume lifts that one.

const (
	kindSpaceRetry = "space retry"
	spaceHeldState = "paused: its space's Pairbook can't be reached"
	spaceHeldNote  = spaceHeldState + " · resumes by itself · /pair resume to try now"
)

func init() { responseHandlers[kindSpaceRetry] = (*Model).spaceRetryResult }

// spaceHeldHere: contact is paused by its spaces, not by this operator.
func (m *Model) spaceHeldHere(contact string) bool {
	c, ok := m.contact(contact)
	return ok && spaceHeld(c)
}

// spaceHeld: c's spaces hold it paused, and this operator didn't pause it.
func spaceHeld(c protocol.PairingContactView) bool {
	return !pausedHere(c) && c.State == protocol.LinkPaused && c.PausedReason != ""
}

// spaceRetry asks the broker to read the holding spaces' maps now.
func (m *Model) spaceRetry(contact string) tea.Cmd {
	m.status = "resume: asking the Pairbook again…"
	return m.request(kindSpaceRetry, protocol.Message{Type: protocol.TypeOperatorSpace, SpaceRequest: &protocol.SpaceRequest{Op: protocol.SpaceOpMapRetry, Contact: contact}}, contact)
}

// spaceRetryResult says whether the spaces answered.
func (m *Model) spaceRetryResult(_ pendingRequest, resp protocol.Message) tea.Cmd {
	if resp.Type != protocol.TypeOperatorSpaceResult || resp.SpaceResult == nil {
		m.status = "resume refused: " + refusalReason(resp)
		return nil
	}
	m.status = retryStatus(resp.SpaceResult.Retried)
	m.refreshDirectory()
	return nil
}

// retryStatus: a space answered, so the link's own state now says whether
// it resumed or the space withdrew it; else why none did.
func retryStatus(retried []protocol.SpaceRetry) string {
	var why []string
	for _, r := range retried {
		if r.OK {
			return "the Pairbook answered: the link shows where it stands now"
		}
		why = append(why, r.Error)
	}
	return "still paused, it resumes by itself once the Pairbook answers: " + strings.Join(why, "; ")
}

// pauseNoteOf is why c is paused, by this operator or by its spaces; ""
// when it isn't.
func pauseNoteOf(c protocol.PairingContactView) string {
	switch {
	case pausedHere(c):
		return pausedNote
	case spaceHeld(c):
		return spaceHeldNote
	}
	return ""
}
