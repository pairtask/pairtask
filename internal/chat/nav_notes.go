package chat

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The nav's quieter rows (#673): rooms on paired machines with the rooms,
// owners only for other people, machines without a name, and dim notes
// under a row for what it folds away.

func (m *Model) localRoomItem(e conversationEntry) navItem {
	it := m.markWaiting(m.convItem(navRooms, e, "#", e.key.room))
	if r := m.roomInfo(e.key.room); len(r.Members) > 0 {
		it.notes = append(it.notes, navNote{depth: 2, text: localRoomMembers(r)})
	}
	return it
}

// hostedItem is a room on a paired machine, "# room @machine".
func (m *Model) hostedItem(e conversationEntry) navItem {
	it := m.convItem(navRooms, e, "#", e.key.room)
	it = m.markWaiting(it)
	it.aside, it.asideCut = m.roomHost(e.key)
	if !m.current(e.key) {
		it.aside += " (ended)"
	} else if len(m.roomAgentsHere(e.key)) != 0 {
		it.notes = append(it.notes, navNote{depth: 2, text: m.hostedMembers(e.key)})
	}
	it.unread = e.view.Unread
	return it
}

// roomHost is a hosted room's "@machine", and whether that machine's sync
// is cut (#673).
func (m *Model) roomHost(key viewKey) (string, bool) {
	c, ok := m.contact(key.contact)
	if !ok {
		return "", false
	}
	_, word := m.contactTone(contactKey(key.contact), c)
	return "@" + safe(navMachineName(c)), word == wordSyncCut
}

// listedAbove takes out of a space's rows each host DIRECT PEERS lists
// already, with its agents, and names them once under the space instead:
// "+ machine, above" (#673). The space's host count keeps them.
func listedAbove(items []navItem, direct map[viewKey]bool) []navItem {
	out := items[:1:1]
	var above []string
	skipping := false
	for _, it := range items[1:] {
		if it.kind == navHost {
			skipping = it.key.isContact() && direct[it.key]
			if skipping {
				above = append(above, ansi.Strip(it.name))
			}
		}
		if !skipping {
			out = append(out, it)
		}
	}
	if len(above) > 0 {
		last := &out[len(out)-1] // after the space's other hosts, as its last line
		last.notes = append(last.notes, navNote{depth: 2, text: "+ " + strings.Join(above, ", ") + ", above"})
	}
	return out
}

// notSharedHere is why a space lists a host's agent this machine can't write
// to: its operator didn't share it with this machine.
const notSharedHere = "not shared with this machine"

// While a connection is down this count describes the last directory.
func unsharedNote(n int, tone navTone) navNote {
	text := unsharedWords(n)
	if tone == toneAway {
		text = strconv.Itoa(n) + " unshared at last sync"
	}
	return navNote{depth: 4, text: text}
}

// unsharedWords counts a host's agents not shared with this machine.
func unsharedWords(n int) string {
	if n == 1 {
		return "1 agent not shared"
	}
	return strconv.Itoa(n) + " agents not shared"
}

// noNameSet follows a machine shown by its short ID (#673).
const noNameSet = "no name set"

// unnamedAside is "no name set" for a machine with no name anywhere.
func unnamedAside(c protocol.PairingContactView) string {
	if c.LocalName == "" && ownName(c) == "" {
		return noNameSet
	}
	return ""
}

// otherOwner is the owner shown beside a machine: none for one of yours
// (#673), whose owner goes without saying.
func (m *Model) otherOwner(workspace, owner string) string {
	if m.samePerson(workspace) {
		return ""
	}
	if p, ok := m.rosterPerson(workspace); ok && m.ownPerson(p) {
		return ""
	}
	return safe(owner)
}

// navNote is a line under a row that opens nothing: "2 agents not shared",
// "+ machine, above".
type navNote struct {
	depth int
	text  string
}

// contactNeeds is how many of a paired machine's messages wait for your
// acknowledgment: its "!N" in the sidebar (§2).
func (m *Model) contactNeeds(key viewKey) int {
	if !key.isContact() {
		return 0
	}
	if c, ok := m.contact(key.contact); !m.contactAcksAvailable() && (!ok || c.Acks == nil) {
		return 0 // a broker that counts no acks
	}
	return m.ackSummary(key.contact).Unacked
}
