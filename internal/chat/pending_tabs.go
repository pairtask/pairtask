package chat

import (
	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Pending pairings in the bar (#557): a pairing that isn't confirmed on
// both sides yet has its own tab after the live ones, dimmed, named by the
// machine and what it waits on: "waiting for them to accept" when the
// other side still has to, "your approval needed" when this side does.
// Neither takes a message; the composer line says the state and the next
// step instead, and Enter in an approval tab accepts.

// pendingKind is what a pairing waits on, if anything.
type pendingKind int

const (
	notPending pendingKind = iota
	waitingForThem
	approvalNeeded
)

// words are how a pending tab says what it waits on.
func (k pendingKind) words() string {
	switch k {
	case waitingForThem:
		return "waiting for them to accept"
	case approvalNeeded:
		return "your approval needed"
	}
	return ""
}

// pendingPairing is what the pairing with fingerprint waits on: this
// side's approval for a request not yet a confirmed contact, the other
// side for a contact not yet confirmed; an unpaired one waits on nothing.
func (m *Model) pendingPairing(key viewKey) pendingKind {
	switch {
	case m.awaitsHere(key):
		return approvalNeeded
	case m.awaitsThem(key):
		return waitingForThem
	}
	return notPending
}

// awaitsHere: a request from fingerprint waits on this side, and it isn't
// a live contact already: unknown, unconfirmed, or unpaired here and
// asking to pair again.
func (m *Model) awaitsHere(key viewKey) bool {
	_, asked := m.pendingRequest(key)
	return asked && !m.liveContact(key)
}

// liveContact: listed, confirmed on both sides, and not unpaired here.
func (m *Model) liveContact(key viewKey) bool {
	c, ok := m.contact(key.contact)
	return ok && c.Confirmed && !unpairedHere(c)
}

// leaveDecidedRequest: the selected tab was a request alone, and a whole
// listing no longer has it, decided either way. With nothing typed there,
// the chat goes back to All rather than keep an empty tab for it.
func (m *Model) leaveDecidedRequest() {
	if m.decidedRequestTab() && m.compose.draftEmpty() {
		m.selectView(allKey)
	}
}

// decidedRequestTab: the selected contact tab is neither listed as a
// contact nor waiting, by a listing that is complete.
func (m *Model) decidedRequestTab() bool {
	key := m.conv.selected
	if !key.isContact() || !m.wholeListing() {
		return false
	}
	_, listed := m.contact(key.contact)
	return !listed && m.pendingPairing(key) == notPending
}

// wholeListing: the last pairing listing lists every contact and request.
func (m *Model) wholeListing() bool {
	s := m.pairing.snapshot
	if s == nil {
		return false
	}
	return !s.RequestsTruncated && !s.ContactsTruncated
}

// awaitsThem: a listed contact the other side hasn't confirmed, and this
// side hasn't unpaired.
func (m *Model) awaitsThem(key viewKey) bool {
	c, ok := m.contact(key.contact)
	if !ok || unpairedHere(c) {
		return false
	}
	return !c.Confirmed
}

// unconfirmedNote is the card line of a pairing not confirmed on both
// sides: what this side does when it waits here, else that nothing goes.
func (m *Model) unconfirmedNote(c protocol.PairingContactView) string {
	if m.pendingPairing(contactKey(c.IdentityKey)) == approvalNeeded {
		return askedToPair
	}
	return contactConfirming
}

// unpairedCardNote is an unpaired contact's card line: its history is
// read-only, and pairing again needs a fresh code, unless the machine
// already asked to pair again and the request waits here.
func (m *Model) unpairedCardNote(c protocol.PairingContactView) string {
	if m.pendingPairing(contactKey(c.IdentityKey)) == approvalNeeded {
		return repairAsked
	}
	return "read-only: nothing is sent, acknowledged or shared; pairing directly again needs a fresh code"
}

// repairAsked is the card line of an unpaired machine whose request to
// pair again waits here (#557).
const repairAsked = "it asked to pair with yours again; check its key with its owner, then Enter accepts or /pair reject declines. Until then its history here stays read-only and nothing is sent"

// emptySubmit is Enter on an empty composer in a contact tab: it accepts
// the request an approval tab waits on, and does nothing anywhere else.
func (m *Model) emptySubmit(key viewKey) tea.Cmd {
	if m.pendingPairing(key) != approvalNeeded {
		return nil
	}
	return m.acceptHere(key)
}

// pendingRequest is the request from fingerprint waiting on this side.
func (m *Model) pendingRequest(key viewKey) (protocol.PairingRequestView, bool) {
	if s := m.pairing.snapshot; s != nil {
		for _, r := range s.Requests {
			if r.IdentityKey == key.contact && r.State == pendingAcceptance {
				return r, true
			}
		}
	}
	return protocol.PairingRequestView{}, false
}

// requestViews are the tabs of requests waiting on this side.
func (m *Model) requestViews() []viewKey {
	s := m.pairing.snapshot
	if s == nil {
		return nil
	}
	var keys []viewKey
	for _, r := range s.Requests {
		if r.State == pendingAcceptance {
			keys = append(keys, contactKey(r.IdentityKey))
		}
	}
	return keys
}

// pendingLast keeps the order, with the pending pairings moved after the
// rest.
func (m *Model) pendingLast(order []viewKey) []viewKey {
	var live, pending []viewKey
	for _, key := range order {
		if key.isContact() && m.pendingPairing(key) != notPending {
			pending = append(pending, key)
		} else {
			live = append(live, key)
		}
	}
	return append(live, pending...)
}

// pendingContact is the contact a pending tab shows: the listed one, or,
// for a request only, its key and the name it asked under.
func (m *Model) pendingContact(key viewKey) (protocol.PairingContactView, bool) {
	if c, ok := m.contact(key.contact); ok {
		return c, true
	}
	if r, ok := m.pendingRequest(key); ok {
		return protocol.PairingContactView{IdentityKey: r.IdentityKey, Name: r.Name}, true
	}
	return protocol.PairingContactView{}, false
}

// pendingLine is a pending tab's composer line: its state and next step.
func pendingLine(k pendingKind) string {
	if k == approvalNeeded {
		return "your approval needed · Enter accepts · /pair reject declines"
	}
	return "waiting for them to accept · nothing is sent until they do"
}

// pendingPlaceholder stands in the empty composer of a pending tab: no
// message goes until the pairing is confirmed.
func pendingPlaceholder(k pendingKind) string {
	if k == approvalNeeded {
		return "Enter accepts this pairing · / for commands"
	}
	return "No messages until they accept · / for commands"
}

// acceptHere accepts the request in the selected approval tab, by its
// full key, as /pair accept would.
func (m *Model) acceptHere(key viewKey) tea.Cmd {
	return m.pairCommand(argument(protocol.PairingOpAccept + " " + protocol.KeyDigest(key.contact)))
}
