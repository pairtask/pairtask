package chat

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// /rooms room first (#643): /rooms ROOM ACTION ... reads as the verb-first
// line /room already takes, and the group words belong to /rooms alone.

// roomActions are what /rooms ROOM ACTION does to a room, as the room's
// own menu offers them; offer needs a team space's tab. add-person and
// remove-person act on a paired machine's person (#643).
var roomActions = []string{"add", "remove", "delete", actionAddPerson, actionRemovePerson, "offer"}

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
	case personAction(fields[0]):
		return m.roomPeopleCommand(fields)
	case fields[0] == actionLeave:
		return m.leaveHostedCommand(fields)
	case fields[0] == actionPost:
		return m.roomPostCommand(roomPostLine{fields[1], afterWords(string(arg), 2)})
	case fields[0] == "delete":
		return m.deleteRoom(fields[1])
	}
	return m.openRoom(fields[0])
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
