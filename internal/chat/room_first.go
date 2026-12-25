package chat

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// /rooms room first (#643): /rooms ROOM ACTION ... reads as the verb-first
// line, /rooms ACTION ROOM ..., and the group words are never a room's name.

// roomActions are what /rooms ROOM ACTION does to a room, as the room's
// own menu offers them; offer needs a team space's tab. add-person and
// remove-person act on a paired machine's person (#643).
var roomActions = []string{actionMembers, "add", "remove", "delete", actionAddPerson, actionRemovePerson, "offer"}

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

// roomCommand is /rooms once its line is verb first and no group word:
// the list, a verb, or a room's name to open.
func (m *Model) roomCommand(arg argument) tea.Cmd {
	fields := strings.Fields(string(arg))
	if len(fields) == 0 {
		m.panel = &panel{kind: panelRooms}
		return nil
	}
	if run, ok := roomVerbRuns[fields[0]]; ok {
		return run(m, roomLine{fields, arg})
	}
	return m.openRoom(fields[0])
}

// roomLine is a verb-first /rooms line: its words, and as typed.
type roomLine struct {
	fields []string
	raw    argument
}

// roomVerbRuns is what each /rooms verb runs.
var roomVerbRuns = map[string]func(*Model, roomLine) tea.Cmd{
	"add":              func(m *Model, l roomLine) tea.Cmd { return m.roomMembersCommand(l.fields) },
	"remove":           func(m *Model, l roomLine) tea.Cmd { return m.roomMembersCommand(l.fields) },
	"delete":           func(m *Model, l roomLine) tea.Cmd { return m.deleteRoom(l.fields[1]) },
	actionOpen:         func(m *Model, l roomLine) tea.Cmd { return m.openNamed(l.fields[1]) },
	actionMembers:      func(m *Model, l roomLine) tea.Cmd { return m.membersOf(l.fields[1]) },
	actionAddPerson:    func(m *Model, l roomLine) tea.Cmd { return m.roomPeopleCommand(l.fields) },
	actionRemovePerson: func(m *Model, l roomLine) tea.Cmd { return m.roomPeopleCommand(l.fields) },
	actionLeave:        func(m *Model, l roomLine) tea.Cmd { return m.leaveHostedCommand(l.fields) },
	actionPost: func(m *Model, l roomLine) tea.Cmd {
		return m.roomPostCommand(roomPostLine{l.fields[1], afterWords(string(l.raw), 2)})
	},
}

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
