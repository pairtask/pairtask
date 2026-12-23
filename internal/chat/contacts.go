package chat

import (
	"cmp"
	"net"
	"strings"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Contact conversations (#178): one per paired workspace, keyed by its full
// identity fingerprint, never by a name, so a workspace called "operator"
// or like an agent can't stand in for either. Its messages (#210) are in
// contact_messages.go.

const kindPairingQuiet = "pairing quiet"

func contactKey(fingerprint string) viewKey { return viewKey{contact: fingerprint} }

func (k viewKey) isContact() bool { return k.contact != "" }

// contactLabel names a contact tab by its identity only; the peer's own
// display name, which it chose, appears in the conversation's notice.
func contactLabel(fingerprint string) string {
	short := fingerprint
	if len(short) > 15 {
		short = short[:15] + "…"
	}
	return "⇄ workspace " + safe(short)
}

// defaultPairingName is the name a workspace pairs under unless told
// otherwise; it tells nobody apart, so it is never shown as a name.
const defaultPairingName = peer.DefaultPairingName

// contactDisplay names a paired workspace for people: the name this side
// has for it, else the address this side dials, else its short key. A name
// is display only; the ⇄ before it always marks a workspace, never an agent.
func contactDisplay(c protocol.PairingContactView) string {
	if name := workspaceName(c); name != "" {
		return name
	}
	if host := dialedHost(c); host != "" {
		return host
	}
	return protocol.ShortKey(c.IdentityKey)
}

// machineLabelOf is how a paired machine is shown (#557), with four hex
// of its key: this operator's own rename when there is one (here only),
// else the name it signed for itself, else the one it gave when it paired,
// "siamion-home-sandbox · e926", or "Unnamed · e926". Never an address:
// commands and @-names keep contactDisplay, and a pick resolves by key.
func machineLabelOf(c protocol.PairingContactView) string {
	name := c.LocalName // this operator's own rename wins, here only
	if name == "" {
		name = ownName(c)
	}
	return protocol.MachineLabel(name, c.IdentityKey)
}

// ownName is the machine's name before this operator's own rename: the
// one its Pairbook gave it, the one it signed, or the one it paired under;
// "" when it has none.
func ownName(c protocol.PairingContactView) string {
	return cmp.Or(c.GivenName, c.MachineName, shownName(c.Name))
}

// contactLabelOf is how a paired machine is shown in its tab, header and
// composer: its name, with four hex of its key only when another machine
// here has the same name or it has none (the home desktop's nav rule,
// 2026-12-08); its short key when the snapshot doesn't list it. /pair
// status and the commands keep the key.
func (m *Model) contactLabelOf(key viewKey) string {
	c, ok := m.pendingContact(key)
	if !ok {
		return protocol.MachineLabel("", key.contact)
	}
	name := c.LocalName
	if name == "" {
		name = ownName(c)
	}
	if name == "" || m.nameShared(machineRef{name: name, key: c.IdentityKey}) {
		return machineLabelOf(c)
	}
	return name
}

// workspaceName is the name this side has for a paired workspace, else
// the one it gives itself, or "".
func workspaceName(c protocol.PairingContactView) string {
	if c.LocalName != "" {
		return c.LocalName
	}
	return shownName(c.Name)
}

// shownName is a workspace's name worth showing, or "".
func shownName(name string) string {
	name = strings.TrimSpace(name)
	if name == defaultPairingName {
		return ""
	}
	return name
}

// dialedHost is the host this side dials the contact at, or "".
func dialedHost(c protocol.PairingContactView) string {
	if host, _, err := net.SplitHostPort(c.Destination); err == nil {
		return host
	}
	return c.Destination
}

// contactTitle is the display name of a contact conversation.
func (m *Model) contactTitle(key viewKey) string {
	if c, ok := m.contact(key.contact); ok {
		return contactDisplay(c)
	}
	return protocol.ShortKey(key.contact)
}

// contactViews are the contacts from the latest pairing snapshot, one per
// identity.
func (m *Model) contactViews() []viewKey {
	s := m.pairing.snapshot
	if s == nil {
		return nil
	}
	keys := make([]viewKey, 0, len(s.Contacts))
	for _, c := range s.Contacts {
		keys = append(keys, contactKey(c.IdentityKey))
	}
	return keys
}

// contact is the snapshot's view of one contact.
func (m *Model) contact(fingerprint string) (protocol.PairingContactView, bool) {
	if s := m.pairing.snapshot; s != nil {
		for _, c := range s.Contacts {
			if c.IdentityKey == fingerprint {
				return c, true
			}
		}
	}
	return protocol.PairingContactView{}, false
}

// contactNotice is why the agent addressing rules don't apply in a
// contact tab: its composer sends to the workspace instead (contactSubmit).
func (m *Model) contactNotice(key viewKey) string {
	if !m.contactsAvailable() {
		return "this broker doesn't carry contact messages; upgrade it"
	}
	return m.sendRefusal(key.contact)
}

// sendRefusal is why nothing is sent to a contact: unpaired, or not yet
// confirmed on both sides; "" when it can be.
func (m *Model) sendRefusal(contact string) string {
	switch {
	case m.unpairedContact(contact):
		return unpairedRefusal
	case !m.confirmedContact(contact):
		return contactConfirming
	}
	return ""
}

// contactHint is the composer's line in a contact tab.
func (m *Model) contactHint(key viewKey) string { return plainSegments(m.contactSegments(key)) }

// contactSegments is that line in parts: the tab, who the draft goes to,
// and when it leaves.
func (m *Model) contactSegments(key viewKey) []hintSegment {
	if m.endedTab(key) {
		return []hintSegment{{"Membership changed · /rooms to see current rooms", mutedStyle}}
	}
	if key.agentsOnly {
		return []hintSegment{{"Agents only · the host can add you to post", mutedStyle}}
	}
	if p := m.pendingPairing(key); p != notPending && m.contactsAvailable() {
		return []hintSegment{{pendingLine(p), mutedStyle}}
	}
	if notice := m.contactNotice(key); notice != "" {
		return []hintSegment{{"✗ " + notice, blockedStyle}}
	}
	segs := m.recipientSegments(key)
	if strings.HasPrefix(segs[0].text, "→ ") { // a recipient, not a reason: the line reads "to …" (§7)
		segs = append([]hintSegment{{"to ", lipgloss.NewStyle()}, {strings.TrimPrefix(segs[0].text, "→ "), segs[0].style}}, segs[1:]...)
	}
	return append(segs, m.departureSegment(key))
}

// departureSegment is when a draft leaves. A pause comes first: nothing
// leaves until it ends. While the machine's sync is failing it is yellow:
// delivery may be late (#673); rounds can fail while some messages still
// get through, so it never claims they are held.
func (m *Model) departureSegment(key viewKey) hintSegment {
	c, ok := m.contact(key.contact)
	if !ok {
		return hintSegment{}
	}
	if note := pauseNoteOf(c); note != "" {
		return hintSegment{" · " + note, warnStyle}
	}
	if stateOf(c).word == wordSyncCut {
		return hintSegment{" · " + wordSyncCut + " · delivery may be delayed", navAway} // the line names the machine already
	}
	return hintSegment{} // when it leaves in the usual way is /info's (§4)
}

// refreshContacts quietly reads the pairing state after a baseline, so
// contact conversations appear without a /pair.
func (m *Model) refreshContacts() tea.Cmd {
	if !m.session.HasCapability(protocol.CapabilityPairingContacts) {
		return nil
	}
	return m.request(kindPairingQuiet, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpList},
		protocol.PairingOpList)
}

// pairingChanged reads the pairing state again after a background change:
// one quiet read at a time, and one more after it if changes kept coming.
func (m *Model) pairingChanged() tea.Cmd {
	if m.requested(kindPairingQuiet, protocol.PairingOpList) {
		m.pairing.stale = true
		return nil
	}
	return m.refreshContacts()
}

// quietPairingResult keeps the snapshot, without its code and without
// opening the panel or touching the draft.
func (m *Model) quietPairingResult(_ pendingRequest, resp protocol.Message) tea.Cmd {
	if resp.Type == protocol.TypeOperatorPairingResult && resp.PairingResult != nil {
		snapshot := *resp.PairingResult
		snapshot.Invitation = withoutCode(snapshot.Invitation)
		m.keepSnapshot(&snapshot)
		m.refreshDirectory()
		m.pairMenuLoaded()
	} else {
		m.quietReadFailed(resp)
	}
	if !m.pairing.stale {
		return m.armWaitCheck()
	}
	m.pairing.stale = false
	return tea.Batch(m.refreshContacts(), m.armWaitCheck())
}

// quietReadFailed marks the kept listing as no longer current, so what
// is read from it says so, and tells the menu that asked for it.
func (m *Model) quietReadFailed(resp protocol.Message) {
	m.pairing.refreshErr = brokerReason(resp)
	if m.pairing.menuWanted {
		m.pairing.menuWanted = false
		m.status = "pairing state unreadable: " + m.pairing.refreshErr
	}
}

func withoutCode(inv *protocol.InvitationView) *protocol.InvitationView {
	if inv == nil {
		return nil
	}
	copied := *inv
	copied.Code = ""
	return &copied
}
