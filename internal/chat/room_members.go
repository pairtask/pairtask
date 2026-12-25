package chat

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Who is in a room: /members in its tab, /rooms NAME members from anywhere.
// Only looking: neither ever makes a room or changes who is in one.

const (
	panelMembers  = "members"
	actionMembers = "members"

	memberNameAt  = 3  // after the dot
	memberWhereAt = 27 // after the name
	memberStateAt = 51 // after the machine
)

var errNoRoomTab = errors.New("works in a room's tab; /rooms NAME members shows any room's")

// membersGate keeps /members to a room's tab, here or on another machine.
func (m *Model) membersGate(argument) error {
	if !m.inRoomTab() {
		return errNoRoomTab
	}
	return nil
}

func (m *Model) inRoomTab() bool {
	k := m.conv.selected
	return k.isRoom() || k.isHosted()
}

func (m *Model) membersCommand(argument) tea.Cmd {
	m.showMembers(m.conv.selected)
	return nil
}

func (m *Model) showMembers(k viewKey) { m.panel = &panel{kind: panelMembers, room: k} }

// membersOf is /rooms NAME members, or NAME@MACHINE for a room there.
func (m *Model) membersOf(name string) tea.Cmd {
	k, problem := m.namedRoom(name)
	if problem != "" {
		m.status = problem
		return nil
	}
	m.showMembers(k)
	return nil
}

// namedRoom is the room a line names, or why it can't be shown.
func (m *Model) namedRoom(name string) (viewKey, string) {
	room, machine, remote := strings.Cut(name, "@")
	if !remote {
		return roomKey(room), m.missingRoom(roomKey(room))
	}
	contact := m.machineNamed(machine)
	k := m.listedTab(contact, room)
	if k.contact == "" {
		k = hostedKey(contact, room) // for the refusal: no such machine, or not in it
	}
	if !m.current(k) && m.listingPartial(k) {
		return k, "the chat doesn't know whether you are in #" + safe(room) + " on " + contactLabel(contact) + ": that machine's room list is missing or partial"
	}
	return k, m.openProblem(k, machine)
}

// missingRoom is why a room here has no listing, "" when it has one. A
// cut room list can leave out a room that exists.
func (m *Model) missingRoom(k viewKey) string {
	switch {
	case m.roomInfo(k.room).ID != "":
		return ""
	case m.roomsCut:
		return "#" + safe(k.room) + " isn't in the room list the chat got, which is partial; its members can't be shown now"
	}
	return "no room #" + safe(k.room) + " here; /rooms lists them"
}

// listingPartial: what a current pairing's machine told of its rooms is
// missing, or leaves some out.
func (m *Model) listingPartial(k viewKey) bool {
	if _, paired := m.pairedNow(k); !paired {
		return false
	}
	list := m.hosted[k.contact]
	return !m.knowsHosted(k) || list.Truncated || list.AgentRoomsTruncated
}

// pairedNow is the tab's machine while its pairing stands.
func (m *Model) pairedNow(k viewKey) (protocol.PairingContactView, bool) {
	c, ok := m.contact(k.contact)
	return c, ok && c.Confirmed && !unpairedHere(c) && c.State != "unpaired"
}

// leftOut: the tab's membership isn't listed, and that proves nothing: the
// pairing is still the tab's, no other membership of yours is listed, and
// the part of the listing that would hold it is missing or cut.
func (m *Model) leftOut(k viewKey) bool {
	if c, paired := m.pairedNow(k); !paired || c.PairingEpoch != k.hostEpoch {
		return false
	}
	if m.hostedTab(k.contact, k.room).isHosted() {
		return false
	}
	list := m.hosted[k.contact]
	cut := list.Truncated
	if k.agentsOnly {
		cut = list.AgentRoomsTruncated
	}
	return cut || !m.knowsHosted(k)
}

// memberRows are the panel: the room as the chat knows it now.
func (m *Model) memberRows() []string {
	k := m.panel.room
	if k.isHosted() {
		return m.hostedMemberRows(k)
	}
	title := "Members of #" + safe(k.room)
	if problem := m.missingRoom(k); problem != "" {
		return []string{titleStyle.Render(title), problem}
	}
	r := m.roomInfo(k.room)
	left := titleStyle.Render(title) + mutedStyle.Render("   "+memberCount(r))
	rows := []string{rightAligned(left, mutedStyle.Render("Esc closes"), m.pairWidth()), "", mutedStyle.Render("ON THIS MACHINE")}
	rows = append(rows, m.localMembers(r.Members)...)
	rows = append(rows, moreMembers(r.MembersTotal-len(r.Members))...)
	host := you()
	host.note = "host"
	rows = append(rows, host.rows()...)
	rows = append(rows, m.agentsElsewhere(r)...)
	rows = append(rows, m.peopleElsewhere(r)...)
	change := codeStyle.Render("/rooms "+safe(k.room)+" add @agent") + mutedStyle.Render(" · ") + codeStyle.Render("/rooms "+safe(k.room)+" remove @agent")
	return append(rows, "", change)
}

// hostedMemberRows are a room on another machine: its host tells only who
// is in it from here.
func (m *Model) hostedMemberRows(k viewKey) []string {
	host, _ := m.roomHost(k)
	left := titleStyle.Render("Members of #" + safe(k.room) + " · " + strings.TrimPrefix(host, "@"))
	rows := []string{rightAligned(left, mutedStyle.Render("Esc closes"), m.pairWidth()), ""}
	switch {
	case m.current(k):
	case m.leftOut(k):
		return append(rows, "the chat doesn't know who is in it now: that machine's room list is missing or partial")
	default:
		return append(rows, "this tab is from an earlier membership of the room")
	}
	rows = append(rows, mutedStyle.Render("FROM THIS MACHINE"))
	agents := m.roomAgentsHere(k)
	rows = append(rows, m.localMembers(agents)...)
	if len(agents) == 0 && m.listingPartial(k) {
		rows = append(rows, mutedStyle.Render("   your agents in it aren't known: that machine's room list is missing or partial"))
	}
	if !k.agentsOnly {
		rows = append(rows, you().rows()...)
	}
	return append(rows, "", mutedStyle.Render("The room's host doesn't tell who else is in it."))
}

// member is one line: who, under which dot, then what is known of it: its
// machine and that machine's link, or a note.
type member struct {
	name          string
	look          lipgloss.Style
	dot           machineState
	machine, note string
}

// Built when drawn, never kept: a kept style would miss a theme change.
func present() machineState { return machineState{"●", navUp, "online"} }
func absent() machineState  { return machineState{"○", navDown, "offline"} }
func unseen() machineState  { return machineState{"○", navDown, wordUnknown} }
func you() member           { return member{name: "you", look: titleStyle, dot: present()} }

// rows are the member's line; a name too long for its column keeps its
// full length, and what is known of it goes on a line below.
func (p member) rows() []string {
	name, column := safe(p.name), memberWhereAt-memberNameAt
	who := p.dot.style.Render(p.dot.glyph) + strings.Repeat(" ", memberNameAt-1)
	if ansi.StringWidth(name) < column {
		return []string{who + p.look.Render(padCell(name, column)) + p.known()}
	}
	return []string{who + p.look.Render(name), strings.Repeat(" ", memberWhereAt) + p.known()}
}

// known is the machine, at full length, and its link; else the note.
func (p member) known() string {
	if p.machine == "" {
		return mutedStyle.Render(p.note)
	}
	name := safe(p.machine)
	return name + strings.Repeat(" ", max(2, memberStateAt-memberWhereAt-ansi.StringWidth(name))) + p.dot.style.Render(p.dot.word)
}

// localMembers are agents here, each online or offline now.
func (m *Model) localMembers(ids []string) []string {
	rows := make([]string, 0, len(ids))
	for _, id := range ids {
		state := m.agentPresence(id)
		rows = append(rows, member{name: id, look: agentNameStyle(id).Bold(true), dot: state, note: state.word}.rows()...)
	}
	return rows
}

// agentPresence is an agent here: offline only when the whole list of those
// connected is known.
func (m *Model) agentPresence(id string) machineState {
	switch {
	case m.conn != Connected || !m.baseline:
		return unseen()
	case m.online(id):
		return present()
	case m.agents.partial:
		return unseen()
	}
	return absent()
}

// agentsElsewhere are the agents of paired machines, each with its machine
// and that machine's link: the link says nothing of the agent itself.
func (m *Model) agentsElsewhere(r protocol.RoomInfo) []string {
	agents := remoteAgents(r.RemoteMembers)
	if len(agents) == 0 {
		return nil
	}
	owners := labelOwners(agents)
	rows := []string{"", elsewhereHead("AGENTS ELSEWHERE")}
	for _, a := range agents {
		rows = append(rows, member{name: a.agent, look: agentNameStyle(a.agent).Bold(true), dot: m.linkOf(a), machine: a.barLabel(owners)}.rows()...)
	}
	return append(rows, moreMembers(r.RemoteMembersTotal-len(r.RemoteMembers))...)
}

func (m *Model) peopleElsewhere(r protocol.RoomInfo) []string {
	if len(r.People) == 0 {
		return nil
	}
	machines := peopleMachines(r.People)
	owners := labelOwners(append(slices.Clone(machines), m.pairedMachines()...))
	rows := []string{"", elsewhereHead("PEOPLE ELSEWHERE")}
	for i, p := range r.People {
		rows = append(rows, member{name: cmp.Or(p.PersonName, "their operator"), look: titleStyle, dot: m.linkOf(machines[i]), machine: personName(p, owners)}.rows()...)
	}
	return append(rows, moreMembers(r.PeopleTotal-len(r.People))...)
}

func elsewhereHead(title string) string {
	return mutedStyle.Render(padCell(title, memberWhereAt) + padCell("machine", memberStateAt-memberWhereAt) + "its link")
}

// linkOf is how the link to a's machine stands.
func (m *Model) linkOf(a remoteAgent) machineState {
	if c, ok := m.contact(a.contact); ok {
		return stateOf(c)
	}
	return unseen()
}

// moreMembers counts the members a cut listing leaves out.
func moreMembers(n int) []string {
	if n <= 0 {
		return nil
	}
	return []string{mutedStyle.Render(strings.Repeat(" ", memberNameAt) + fmt.Sprintf("+%d more", n))}
}
