package chat

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
		if m.roomInfo(room).ID == "" {
			return viewKey{}, "no room #" + safe(room) + " here; /rooms lists them"
		}
		return roomKey(room), ""
	}
	contact := m.machineNamed(machine)
	k := m.listedTab(contact, room)
	if k.contact == "" {
		k = hostedKey(contact, room) // for the refusal: no such machine, or not in it
	}
	return k, m.openProblem(k, machine)
}

// memberRows are the panel: the room as the chat knows it now.
func (m *Model) memberRows() []string {
	k := m.panel.room
	if k.isHosted() {
		return m.hostedMemberRows(k)
	}
	title := "Members of #" + safe(k.room)
	r := m.roomInfo(k.room)
	if r.ID == "" {
		return []string{titleStyle.Render(title), "this room is no longer listed here"}
	}
	left := titleStyle.Render(title) + mutedStyle.Render("   "+memberCount(r))
	rows := []string{rightAligned(left, mutedStyle.Render("Esc closes"), m.pairWidth()), "", mutedStyle.Render("ON THIS MACHINE")}
	rows = append(rows, m.localMembers(r.Members)...)
	rows = append(rows, moreMembers(r.MembersTotal-len(r.Members))...)
	rows = append(rows, you().row(mutedStyle.Render("host")))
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
	if !m.current(k) {
		return append(rows, "this tab is from an earlier membership of the room")
	}
	rows = append(rows, mutedStyle.Render("FROM THIS MACHINE"))
	rows = append(rows, m.localMembers(m.roomAgentsHere(k))...)
	if !k.agentsOnly {
		rows = append(rows, you().row(""))
	}
	return append(rows, "", mutedStyle.Render("The room's host doesn't tell who else is in it."))
}

// member is one line's start: who, under which dot.
type member struct {
	name string
	look lipgloss.Style
	dot  machineState
}

// Built when drawn, never kept: a kept style would miss a theme change.
func present() machineState { return machineState{"●", navUp, "online"} }
func absent() machineState  { return machineState{"○", navDown, "offline"} }
func unseen() machineState  { return machineState{"○", navDown, wordUnknown} }
func you() member           { return member{"you", titleStyle, present()} }

// row is the member's line, then what is known of it, styled.
func (p member) row(known string) string {
	name := p.look.Render(padCell(safe(p.name), memberWhereAt-memberNameAt))
	return p.dot.style.Render(p.dot.glyph) + strings.Repeat(" ", memberNameAt-1) + name + known
}

// localMembers are agents here, each online or offline now.
func (m *Model) localMembers(ids []string) []string {
	rows := make([]string, 0, len(ids))
	for _, id := range ids {
		state := m.agentPresence(id)
		rows = append(rows, member{id, agentNameStyle(id).Bold(true), state}.row(mutedStyle.Render(state.word)))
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
		link := m.linkOf(a.contact)
		rows = append(rows, member{a.agent, agentNameStyle(a.agent).Bold(true), link}.row(atMachine(a.barLabel(owners), link)))
	}
	return append(rows, moreMembers(r.RemoteMembersTotal-len(r.RemoteMembers))...)
}

func (m *Model) peopleElsewhere(r protocol.RoomInfo) []string {
	if len(r.People) == 0 {
		return nil
	}
	owners := labelOwners(append(peopleMachines(r.People), m.pairedMachines()...))
	rows := []string{"", elsewhereHead("PEOPLE ELSEWHERE")}
	for _, p := range r.People {
		link := m.linkOf(p.Contact)
		rows = append(rows, member{cmp.Or(p.PersonName, "their operator"), titleStyle, link}.row(atMachine(personName(p, owners), link)))
	}
	return append(rows, moreMembers(r.PeopleTotal-len(r.People))...)
}

func elsewhereHead(title string) string {
	return mutedStyle.Render(padCell(title, memberWhereAt) + padCell("machine", memberStateAt-memberWhereAt) + "its link")
}

// atMachine is a machine's name and how its link stands.
func atMachine(name string, link machineState) string {
	return padCell(safe(name), memberStateAt-memberWhereAt) + link.style.Render(link.word)
}

func (m *Model) linkOf(contact string) machineState {
	if c, ok := m.contact(contact); ok {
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
