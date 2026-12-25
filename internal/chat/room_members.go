package chat

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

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
	room, machine, remote := strings.Cut(name, "@")
	if remote {
		return m.membersThere(room, machine)
	}
	if m.roomInfo(room).ID == "" {
		m.status = "no room #" + safe(room) + " here; /rooms lists them"
		return nil
	}
	m.showMembers(roomKey(room))
	return nil
}

func (m *Model) membersThere(room, machine string) tea.Cmd {
	contact := m.machineNamed(machine)
	k := m.listedTab(contact, room)
	if k.contact == "" {
		k = hostedKey(contact, room) // for the refusal: no such machine, or not in it
	}
	if problem := m.openProblem(k, machine); problem != "" {
		m.status = problem
		return nil
	}
	m.showMembers(k)
	return nil
}

// memberRows are the panel: the room as the chat knows it now.
func (m *Model) memberRows() []string {
	k := m.panel.room
	if k.isHosted() {
		return m.hostedMemberRows(k)
	}
	r := m.roomInfo(k.room)
	if r.ID == "" {
		return []string{m.membersTitle("#"+safe(k.room), ""), "this room is no longer listed here"}
	}
	rows := []string{m.membersTitle("#"+safe(k.room), memberCount(r)), "", mutedStyle.Render("ON THIS MACHINE")}
	rows = append(rows, m.localMemberRows(r.Members)...)
	rows = append(rows, moreMembers(r.MembersTotal-len(r.Members))...)
	rows = append(rows, youRow("host"))
	rows = append(rows, m.guestAgentRows(r)...)
	rows = append(rows, m.guestPeopleRows(r)...)
	return append(rows, "", codeStyle.Render("/rooms "+safe(k.room)+" add @agent")+mutedStyle.Render(" · ")+codeStyle.Render("/rooms "+safe(k.room)+" remove @agent"))
}

// hostedMemberRows are a room on another machine: its host tells only who
// is in it from here.
func (m *Model) hostedMemberRows(k viewKey) []string {
	host, _ := m.roomHost(k)
	rows := []string{m.membersTitle("#"+safe(k.room)+" · "+strings.TrimPrefix(host, "@"), ""), ""}
	if !m.current(k) {
		return append(rows, "this tab is from an earlier membership of the room")
	}
	rows = append(rows, mutedStyle.Render("FROM THIS MACHINE"))
	rows = append(rows, m.localMemberRows(m.roomAgentsHere(k))...)
	if !k.agentsOnly {
		rows = append(rows, youRow(""))
	}
	return append(rows, "", mutedStyle.Render("The room's host doesn't tell who else is in it."))
}

func (m *Model) membersTitle(room, count string) string {
	left := titleStyle.Render("Members of "+room) + mutedStyle.Render("   "+count)
	return rightAligned(left, mutedStyle.Render("Esc closes"), m.pairWidth())
}

// localMemberRows are agents here, each online or offline now.
func (m *Model) localMemberRows(ids []string) []string {
	rows := make([]string, 0, len(ids))
	for _, id := range ids {
		dot, state := m.agentPresence(id)
		rows = append(rows, memberRow(dot, agentCell(id, memberWhereAt-memberNameAt), "", mutedStyle.Render(state)))
	}
	return rows
}

// agentPresence is an agent here: offline only when the whole list of those
// connected is known.
func (m *Model) agentPresence(id string) (string, string) {
	switch {
	case m.conn != Connected || !m.baseline:
		return navDown.Render("○"), "unknown"
	case m.online(id):
		return navUp.Render("●"), "online"
	case m.agents.partial:
		return navDown.Render("○"), "unknown"
	}
	return navDown.Render("○"), "offline"
}

func youRow(note string) string {
	return memberRow(navUp.Render("●"), titleStyle.Render(padCell("you", memberWhereAt-memberNameAt)), "", mutedStyle.Render(note))
}

// guestAgentRows are the agents of paired machines, each with its machine
// and that machine's link: the link says nothing of the agent itself.
func (m *Model) guestAgentRows(r protocol.RoomInfo) []string {
	agents := remoteAgents(r.RemoteMembers)
	if len(agents) == 0 {
		return nil
	}
	owners := labelOwners(agents)
	rows := []string{"", guestHead("AGENTS ELSEWHERE")}
	for _, a := range agents {
		rows = append(rows, m.guestRow(a.contact, agentNameStyle(a.agent).Bold(true).Render(padCell(safe(a.agent), memberWhereAt-memberNameAt)), safe(a.barLabel(owners))))
	}
	return append(rows, moreMembers(r.RemoteMembersTotal-len(r.RemoteMembers))...)
}

func (m *Model) guestPeopleRows(r protocol.RoomInfo) []string {
	if len(r.People) == 0 {
		return nil
	}
	owners := labelOwners(append(peopleMachines(r.People), m.pairedMachines()...))
	rows := []string{"", guestHead("PEOPLE ELSEWHERE")}
	for _, p := range r.People {
		machine := safe(personName(p, owners))
		name := safe(p.PersonName)
		if name == "" {
			name = "their operator"
		}
		rows = append(rows, m.guestRow(p.Contact, titleStyle.Render(padCell(name, memberWhereAt-memberNameAt)), machine))
	}
	return append(rows, moreMembers(r.PeopleTotal-len(r.People))...)
}

func guestHead(title string) string {
	return mutedStyle.Render(padCell(title, memberWhereAt) + padCell("machine", memberStateAt-memberWhereAt) + "its link")
}

func (m *Model) guestRow(contact, name, machine string) string {
	state := machineState{"○", mutedStyle, wordUnknown}
	if c, ok := m.contact(contact); ok {
		state = stateOf(c)
	}
	return memberRow(state.style.Render(state.glyph), name, machine, state.style.Render(state.word))
}

func memberRow(dot, name, where, state string) string {
	row := dot + strings.Repeat(" ", memberNameAt-1) + name
	if where != "" {
		row += padCell(where, memberStateAt-memberWhereAt)
	}
	return row + state
}

// moreMembers counts the members a cut listing leaves out.
func moreMembers(n int) []string {
	if n <= 0 {
		return nil
	}
	return []string{mutedStyle.Render(strings.Repeat(" ", memberNameAt) + fmt.Sprintf("+%d more", n))}
}
