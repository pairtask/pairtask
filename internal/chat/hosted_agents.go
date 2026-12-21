package chat

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A room can be on this machine's list through its agents alone (#713).
// Keep that view distinct from every personal generation, even across a
// leave, invitation, or re-pair. Only hostedTab returns a personal tab.
func (m *Model) listedTab(contact, room string) viewKey {
	if k := m.hostedTab(contact, room); k.isHosted() {
		return k
	}
	k := viewKey{contact: contact, room: room, hostEpoch: m.hosted[contact].Pairing, agentsOnly: true}
	if len(m.roomAgentsHere(k)) == 0 {
		return viewKey{}
	}
	return k
}

func (m *Model) roomAgentsHere(k viewKey) []string {
	list := m.hosted[k.contact]
	if list.Pairing != k.hostEpoch || !m.knowsHosted(k) {
		return nil
	}
	for _, a := range list.AgentRooms {
		if a.Room == k.room {
			return a.Agents
		}
	}
	return nil
}

// One entry per host, pairing and room. Personal generations take
// precedence when the person and their agents are both present.
func (m *Model) listedTabs(c protocol.PairingContactView) []viewKey {
	if !m.knowsHosted(contactKey(c.IdentityKey)) {
		return nil
	}
	list := m.hosted[c.IdentityKey]
	seen := make(map[string]bool, len(list.Rooms))
	var tabs []viewKey
	for _, r := range list.Rooms {
		seen[r.Room] = true
		tabs = append(tabs, viewKey{contact: c.IdentityKey, room: r.Room, hostEpoch: list.Pairing, hostGen: r.Gen})
	}
	for _, r := range list.AgentRooms {
		if len(r.Agents) > 0 && !seen[r.Room] {
			tabs = append(tabs, viewKey{contact: c.IdentityKey, room: r.Room, hostEpoch: list.Pairing, agentsOnly: true})
		}
	}
	slices.SortFunc(tabs, func(a, b viewKey) int { return strings.Compare(a.room, b.room) })
	return tabs
}

func (m *Model) hostedMembers(k viewKey) string {
	var names []string
	if !k.agentsOnly {
		names = append(names, "you")
	}
	for _, id := range m.roomAgentsHere(k) {
		names = append(names, "@"+safe(id))
	}
	return strings.Join(names, ", ")
}

func localRoomMembers(r protocol.RoomInfo) string {
	names := []string{"you (host)"}
	for _, id := range r.Members {
		names = append(names, "@"+safe(id))
	}
	text := strings.Join(names, ", ")
	if r.MembersTruncated {
		text += fmt.Sprintf(" (+%d more)", r.MembersTotal-len(r.Members))
	}
	return text
}

func (m *Model) hostedCuts() []string {
	var rows []string
	for _, c := range m.contactsNow() {
		list := m.hosted[c.IdentityKey]
		if !m.knowsHosted(contactKey(c.IdentityKey)) {
			continue
		}
		if list.Truncated || list.AgentRoomsTruncated {
			rows = append(rows, fmt.Sprintf("  (partial room list on %s · more rooms exist)", safe(navMachineName(c))))
		}
	}
	return rows
}

// Never change the destination under someone's hands when membership
// changes. Leave the old tab open, but only keep a second entry in the
// directory when there's a draft to return to.
func (m *Model) keepSelectionListed() bool {
	k := m.conv.selected
	if !m.endedTab(k) || (&view{compose: m.compose}).protected() {
		return true
	}
	return !k.agentsOnly && !m.listedTab(k.contact, k.room).agentsOnly
}

const agentRoomNote = "Only your agents are in this room. Its host can add you if you want to post."

func (m *Model) agentRoomCard(k viewKey) contactLayout {
	if !m.current(k) {
		return contactLayout{header: m.noteRows("Membership changed. Open the current room from /rooms.", mutedStyle)}
	}
	members := m.noteRows("In this room from here · "+m.hostedMembers(k), titleStyle)
	return contactLayout{header: append(members, m.noteRows(agentRoomNote, mutedStyle)...)}
}
