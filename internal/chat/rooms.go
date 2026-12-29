package chat

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Rooms (#153): opt-in spaces for a group's discussion. Each room has a tab;
// a draft there goes to "*" in that room, reaching its members and no one
// else. All keeps everything; the Square is "*" without a room.

const (
	kindRoom       = "room"
	kindRoomDelete = "room delete"
	panelRooms     = "rooms"
)

// roomKey is a room's conversation.
func roomKey(room string) viewKey { return viewKey{room: room} }

func (k viewKey) isRoom() bool { return k.room != "" && k.contact == "" }

// roomEntryViews is a "*" message's conversation: its room's tab, or none
// beyond All for the Square.
func roomEntryViews(e *entry) []viewKey {
	if e.msg.Room == "" {
		return nil
	}
	return []viewKey{roomKey(e.msg.Room)}
}

// roomsCommand is /room: open a room's tab (creating the room when new), or
// add or remove members.
// roomsCommand is /rooms: the room words, and in a team space's tab the
// words for its groups' rooms (#643).
func (m *Model) roomsCommand(arg argument) tea.Cmd {
	fields := roomFirst(strings.Fields(string(arg)))
	if len(fields) > 0 && fields[0] == actionPost {
		return m.roomCommand(arg) // a post's text goes exactly as typed
	}
	if len(fields) > 0 {
		if s, ok := roomsSpec(fields[0]); ok {
			return m.roomsGroupCommand(s, argument(strings.Join(fields[1:], " ")))
		}
	}
	return m.roomCommand(argument(strings.Join(fields, " ")))
}

// roomsGroupCommand runs a /rooms word that acts on the team space's
// groups (#643), with the checks its old command had.
func (m *Model) roomsGroupCommand(s spaceSpec, arg argument) tea.Cmd {
	if err := m.spaceGate(arg); err != nil {
		m.status = "/rooms " + s.rooms + " " + err.Error()
		return nil
	}
	return m.spaceCommandRun(s.verb, arg)
}

// openRoom selects a room's tab, asking the broker to create it first when
// it isn't known yet.
func (m *Model) openRoom(room string) tea.Cmd {
	if m.roomInfo(room).ID != "" {
		m.refreshDirectory()
		m.selectView(roomKey(room))
		return nil
	}
	m.status = "creating #" + room + "…"
	return m.request(kindRoom, protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpCreate, Room: room}, room)
}

func (m *Model) roomMembersCommand(fields []string) tea.Cmd {
	if len(fields) < 3 {
		m.status = "usage: /rooms " + fields[0] + " ROOM @agent …"
		return nil
	}
	op := protocol.RoomOpAdd
	if fields[0] == "remove" {
		op = protocol.RoomOpRemove
	}
	// Every member is read first: one refused sends none, so a change is
	// never sent in part.
	reqs := make([]protocol.Message, 0, len(fields)-2)
	ch := roomChange{op: op, action: fields[0], room: fields[1]}
	for _, id := range fields[2:] {
		req, ok := m.memberRequest(ch, id)
		if !ok {
			m.status = safe(id) + ": that workspace's name changed since it was offered; pick it again"
			return nil
		}
		if problem := m.sharedName(req.Workspace); problem != "" {
			m.status = safe(id) + ": " + problem
			return nil
		}
		reqs = append(reqs, req)
	}
	cmds := make([]tea.Cmd, 0, len(reqs))
	for _, req := range reqs {
		cmds = append(cmds, m.request(kindRoom, req, memberDone[fields[0]], m.memberName(req)))
	}
	m.status = fmt.Sprintf("%s %d in #%s…", op, len(fields)-2, fields[1])
	return tea.Batch(cmds...)
}

const roomRefused = "room change refused: "

// roomResult installs the rooms and, after a create, opens the new tab;
// after a member change it says who was added or removed.
func (m *Model) roomResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if resp.Type != protocol.TypeOperatorRoomResult || resp.RoomList == nil {
		m.status = roomRefused + brokerReason(resp)
		return nil
	}
	m.rooms, m.roomsCut = resp.RoomList.Rooms, resp.RoomList.Truncated
	m.refreshDirectory()
	switch len(req.ids) {
	case 1:
		m.selectView(roomKey(req.ids[0]))
	case 2:
		m.sayMember(req.ids[0], req.ids[1])
		return nil
	}
	m.status = "rooms updated"
	return nil
}

// memberCount is everyone in a room, as its bar lists them (#673): its
// agents here, paired machines' agents (#622) and people (#643), and you.
func memberCount(r protocol.RoomInfo) string {
	n := max(r.MembersTotal, len(r.Members)) + max(r.RemoteMembersTotal, len(r.RemoteMembers)) + max(r.PeopleTotal, len(r.People)) + 1
	if n == 1 {
		return "1 member"
	}
	return fmt.Sprintf("%d members", n)
}

// roomInfo is a room as the latest snapshot has it; the zero value for
// one it lacks.
func (m *Model) roomInfo(id string) protocol.RoomInfo {
	for _, r := range m.rooms {
		if r.ID == id {
			return r
		}
	}
	return protocol.RoomInfo{}
}

// roomRows are the /room panel: every room and its members.
func (m *Model) roomRows() []string {
	rows := []string{titleStyle.Render("Rooms") + mutedStyle.Render("  (Esc closes)")}
	if len(m.rooms) == 0 {
		rows = append(rows, "  no rooms here yet; /rooms NAME creates one and opens its tab")
	}
	for _, r := range m.rooms {
		members := localRoomMembers(r)
		members += remoteMemberText(r.RemoteMembers)
		if r.RemoteMembersTruncated {
			members += fmt.Sprintf(" (+%d more)", r.RemoteMembersTotal-len(r.RemoteMembers))
		}
		members += m.peopleText(r)
		rows = append(rows, fmt.Sprintf("  #%s  %s", safe(r.ID), members))
	}
	if m.roomsCut {
		rows = append(rows, "  (room list is partial: more rooms exist than shown)")
	}
	rows = append(rows, m.hostedRows()...)
	return append(rows, m.roomHints()...)
}

// roomHints are the lines under the room list: what /rooms takes, and in
// a paired machine's tab how to post to or leave a room of its.
func (m *Model) roomHints() []string {
	hints := []string{mutedStyle.Render("  /rooms NAME opens a room · /rooms NAME members · /rooms NAME add @a @b@machine · /rooms NAME add-person MACHINE · /rooms NAME remove @a")}
	if m.conv.selected.isContact() && !m.conv.selected.agentsOnly {
		hints = append(hints, mutedStyle.Render("  this machine's rooms you're in: /rooms post ROOM TEXT · /rooms leave ROOM"))
	}
	return hints
}

// roomArg checks a verb-first /rooms line: nothing, a room name, or a
// verb with what it takes.
func roomArg(a argument) error {
	fields := strings.Fields(string(a))
	if len(fields) == 0 {
		return nil
	}
	if _, ok := roomVerbArgs[fields[0]]; ok {
		return roomVerbArg(fields)
	}

	if len(fields) > 1 {
		return errors.New(roomUsage)
	}
	return protocol.ValidateRoomID(fields[0])
}

const roomUsage = "usage: /rooms NAME, /rooms open NAME, /rooms NAME members, /rooms add NAME @a, /rooms remove NAME @a, /rooms add-person NAME MACHINE, /rooms delete NAME, /rooms post NAME TEXT, /rooms leave NAME"

// roomVerbArgs is how many words each /rooms verb needs, itself included;
// add and remove take any number of members after the room, add-person
// and remove-person any number of machines, and leave any number of
// your agents, none for you (#643).
var roomVerbArgs = map[string]int{"add": 3, "remove": 3, "delete": 2, actionMembers: 2, actionOpen: 2, actionAddPerson: 3, actionRemovePerson: 3, actionLeave: 2, actionPost: 3}

// roomVerbUsage is how a verb's line is written, for its refusal.
var roomVerbUsage = map[string]string{
	"delete":           "usage: /rooms delete NAME",
	actionOpen:         "usage: /rooms open NAME, or NAME@MACHINE for a room on a paired machine",
	actionMembers:      "usage: /rooms NAME members, or NAME@MACHINE members for a room on a paired machine",
	actionAddPerson:    "usage: /rooms NAME add-person MACHINE …",
	actionRemovePerson: "usage: /rooms NAME remove-person MACHINE …",
	actionLeave:        "usage: /rooms leave NAME [@agent …], in the tab of the machine whose room it is",
	actionPost:         "usage: /rooms post NAME TEXT, in the tab of the machine whose room it is",
}

func roomVerbArg(fields []string) error {
	verb := fields[0]
	if !roomVerbCount(verb, len(fields)) {
		return errors.New(cmp.Or(roomVerbUsage[verb], "usage: /rooms "+verb+" ROOM @agent …"))
	}
	if verb == actionOpen || verb == actionMembers {
		room, _, _ := strings.Cut(fields[1], "@") // a room on a paired machine: ROOM@MACHINE (#663)
		return protocol.ValidateRoomID(room)
	}
	return protocol.ValidateRoomID(fields[1])
}

// roomVerbCount: n words are enough for verb, and for delete, open and
// members exactly so.
func roomVerbCount(verb string, n int) bool {
	want := roomVerbArgs[verb]
	switch verb {
	case "delete", actionOpen, actionMembers:
		return n == want
	}
	return n >= want
}

// memberRequest is the room change for one member word. An agent of a
// paired machine is named by the machine's key whenever the chat knows
// which machine the word means (#643); ok is false when its label moved.
func (m *Model) memberRequest(ch roomChange, id string) (protocol.Message, bool) {
	req := qualifiedMember(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: ch.op, Room: ch.room, AgentID: strings.TrimPrefix(id, "@")})
	if req.Workspace == "" {
		return req, true
	}
	contact, ok := m.pickedContact(ch, id)
	if contact == "" && ok {
		contact = m.machineCalled(req.Workspace) // typed by hand, by any of its names
	}
	if contact != "" {
		req.ContactKey, req.Workspace = contact, ""
	}
	return req, ok
}

// qualifiedMember reads a member request's agent@workspace, split at the
// last @, as a paired workspace's agent (#622), which the broker resolves
// by name or key.
func qualifiedMember(req protocol.Message) protocol.Message {
	id := req.AgentID
	if i := strings.LastIndex(id, "@"); i > 0 && i < len(id)-1 {
		req.AgentID, req.Workspace = id[:i], id[i+1:]
	}
	if req.Workspace == hereScope {
		req.Workspace = "" // ours, as the menu writes it
	}
	return req
}

// remoteMemberText is a room's paired workspaces' agents, marked remote
// (#622): "" for none.
func remoteMemberText(members []protocol.RoomRemoteMember) string {
	if len(members) == 0 {
		return ""
	}
	names := make([]string, 0, len(members))
	for _, m := range members {
		names = append(names, m.Agent+"@"+m.Workspace)
	}
	return "  · remote: " + safe(strings.Join(names, ", "))
}
