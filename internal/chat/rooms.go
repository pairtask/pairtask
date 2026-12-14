package chat

import (
	"errors"
	"fmt"
	"slices"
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

func (k viewKey) isRoom() bool { return k.room != "" }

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
// roomsCommand is /rooms: /room's words, and in a team space's tab the
// words for its groups' rooms (#643).
func (m *Model) roomsCommand(arg argument) tea.Cmd {
	fields := roomFirst(strings.Fields(string(arg)))
	if len(fields) > 0 {
		if s, ok := roomsSpec(fields[0]); ok {
			return m.roomsGroupCommand(s, argument(strings.Join(fields[1:], " ")))
		}
	}
	return m.roomCommand(argument(strings.Join(fields, " ")))
}

// roomActions are what /rooms ROOM ACTION does to a room, as the room's
// own menu offers them; offer needs a team space's tab.
var roomActions = []string{"add", "remove", "delete", "offer"}

// roomFirst turns the room-first form, /rooms ROOM ACTION ..., into the
// verb-first one both commands already take: ACTION ROOM ..., and for
// offer, offer GROUP ROOM. Any other line is as typed.
func roomFirst(fields []string) []string {
	if !isRoomFirst(fields) {
		return fields
	}
	room, action, rest := fields[0], fields[1], fields[2:]
	if action == "offer" {
		return append(append([]string{action}, rest...), room)
	}
	return append([]string{action, room}, rest...)
}

// isRoomFirst: the line names a room, then one of its actions.
func isRoomFirst(fields []string) bool {
	if len(fields) < 2 || isRoomsWord(fields[0]) {
		return false
	}
	return slices.Contains(roomActions, fields[1])
}

// isRoomsWord: w is a /rooms word, never a room's name there.
func isRoomsWord(w string) bool {
	_, group := roomsSpec(w)
	return group || roomVerbArgs[w] != 0
}

// roomCommand is /room: list, open, add, remove, delete. A name that is
// also a /rooms word is a room's name here.
func (m *Model) roomCommand(arg argument) tea.Cmd {
	fields := strings.Fields(string(arg))
	switch {
	case len(fields) == 0:
		m.panel = &panel{kind: panelRooms}
		return nil
	case fields[0] == "add" || fields[0] == "remove":
		return m.roomMembersCommand(fields)
	case fields[0] == "delete":
		return m.deleteRoom(fields[1])
	}
	return m.openRoom(fields[0])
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
		m.status = "usage: /room " + fields[0] + " ROOM @agent …"
		return nil
	}
	op := protocol.RoomOpAdd
	if fields[0] == "remove" {
		op = protocol.RoomOpRemove
	}
	var cmds []tea.Cmd
	for _, id := range fields[2:] {
		req, ok := m.memberRequest(roomChange{op: op, action: fields[0], room: fields[1]}, id)
		if !ok {
			m.status = safe(id) + ": that workspace's name changed since it was offered; pick it again"
			return nil
		}
		cmds = append(cmds, m.request(kindRoom, req))
	}
	m.status = fmt.Sprintf("%s %d in #%s…", op, len(fields)-2, fields[1])
	return tea.Batch(cmds...)
}

// roomResult installs the rooms and, after a create, opens the new tab.
func (m *Model) roomResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if resp.Type != protocol.TypeOperatorRoomResult || resp.RoomList == nil {
		m.status = "room change refused: " + brokerReason(resp)
		return nil
	}
	m.rooms, m.roomsCut = resp.RoomList.Rooms, resp.RoomList.Truncated
	m.refreshDirectory()
	if len(req.ids) == 1 {
		m.selectView(roomKey(req.ids[0]))
	}
	m.status = "rooms updated"
	return nil
}

// memberCount is how many a room's post reaches: its members here and,
// named apart, its remote members (#622).
func memberCount(r protocol.RoomInfo) string {
	local := fmt.Sprintf("%d members", len(r.Members))
	if remote := len(r.RemoteMembers); remote > 0 {
		return local + fmt.Sprintf(", %d remote", remote)
	}
	return local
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
		rows = append(rows, "  no rooms yet; /room NAME creates one and opens its tab")
	}
	for _, r := range m.rooms {
		members := "no members"
		if len(r.Members) > 0 {
			members = safe(strings.Join(r.Members, ", "))
		} else if len(r.RemoteMembers) > 0 {
			members = "no members here"
		}
		if r.MembersTruncated {
			members += fmt.Sprintf(" (+%d more)", r.MembersTotal-len(r.Members))
		}
		members += remoteMemberText(r.RemoteMembers)
		rows = append(rows, fmt.Sprintf("  #%s  %s", safe(r.ID), members))
	}
	if m.roomsCut {
		rows = append(rows, "  (room list is partial: more rooms exist than shown)")
	}
	return append(rows, mutedStyle.Render("  /room NAME opens a room · /room add NAME @a @b@workspace · /room remove NAME @a"))
}

// roomArg checks /room: nothing, a room name, or add/remove with a room and
// agents.
// roomsArg checks /rooms: a group word's own arguments, else /room's.
func roomsArg(a argument) error {
	fields := roomFirst(strings.Fields(string(a)))
	a = argument(strings.Join(fields, " "))
	if len(fields) == 0 {
		return nil
	}
	s, ok := roomsSpec(fields[0])
	if !ok {
		return roomArg(a)
	}
	if err := s.check(argument(strings.Join(fields[1:], " "))); err != nil {
		return fmt.Errorf("%s: usage: /rooms %s %s", err, s.rooms, s.usage)
	}
	return nil
}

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

const roomUsage = "usage: /rooms NAME, /rooms add NAME @a, /rooms remove NAME @a, /rooms delete NAME"

// roomVerbArgs is how many words each /room verb needs, itself included;
// add and remove take any number of members after the room.
var roomVerbArgs = map[string]int{"add": 3, "remove": 3, "delete": 2}

func roomVerbArg(fields []string) error {
	verb, want := fields[0], roomVerbArgs[fields[0]]
	switch {
	case verb == "delete" && len(fields) != want:
		return errors.New("usage: /room delete NAME")
	case len(fields) < want:
		return fmt.Errorf("usage: /room %s ROOM @agent …", verb)
	}
	return protocol.ValidateRoomID(fields[1])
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
