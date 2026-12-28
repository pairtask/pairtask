package chat

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Rooms that wait for you: a post tags you, or you were added to a room on
// another machine. The broker says which (rooms_waiting); the chat shows
// them as one card at the end of the conversation you are in, a "new" mark
// in the list and the footer's count, and tells the broker once you have
// the room in front of you.

const kindRoomsWaiting = "rooms_waiting"

// waitingState is what the broker last said waits, and what was said seen.
type waitingState struct {
	list     []protocol.RoomWaiting
	stale    bool // something changed since it was read
	inFlight bool
	seen     map[viewKey]protocol.RoomWaiting // what this chat reported seen, so each is told once
}

// waitingFollowUp reads what waits again once it is stale, and reports the
// room now in front of the person as seen.
func (m *Model) waitingFollowUp() tea.Cmd {
	if !m.ready() || m.waiting.inFlight || !m.session.HasCapability(protocol.CapabilityRoomsWaiting) {
		return nil
	}
	if msg, ok := m.seenNow(); ok {
		m.waiting.inFlight = true
		return m.request(kindRoomsWaiting, msg)
	}
	if !m.waiting.stale {
		return nil
	}
	m.waiting.stale, m.waiting.inFlight = false, true
	return m.request(kindRoomsWaiting, protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpWaiting})
}

// waitingResult keeps the answer. A read that failed leaves what was shown
// and is made again on the next event.
func (m *Model) waitingResult(_ pendingRequest, resp protocol.Message) tea.Cmd {
	m.waiting.inFlight = false
	if resp.RoomsWaiting != nil {
		m.waiting.list = resp.RoomsWaiting.Rooms
	}
	return nil
}

// seenNow is the report for the open room, when it waits and is shown at
// its newest posts: that you were added, and its tags once the newest of
// them is loaded there. Each is reported once.
func (m *Model) seenNow() (protocol.Message, bool) {
	k := m.conv.selected
	if !m.atNewest() {
		return protocol.Message{}, false
	}
	i := slices.IndexFunc(m.waiting.list, func(r protocol.RoomWaiting) bool { return m.waitingKey(r) == k })
	if i < 0 {
		return protocol.Message{}, false
	}
	r := m.waiting.list[i]
	if !m.loaded(k, r.ThroughID) {
		r.Through = 0 // that post isn't here yet: its tag goes on waiting
	}
	told := m.waiting.seen[k]
	if r.Through <= told.Through && (r.Gen == 0 || r.Gen == told.Gen && r.Pairing == told.Pairing) {
		return protocol.Message{}, false
	}
	if m.waiting.seen == nil {
		m.waiting.seen = map[viewKey]protocol.RoomWaiting{}
	}
	m.waiting.seen[k] = r
	return protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpSeen, Room: r.Room, ContactKey: r.Contact, Seq: r.Through, RoomGen: r.Gen, ContactEpoch: r.Pairing}, true
}

// loaded: the message, by its ID where the room is, is among the ones the
// conversation holds.
func (m *Model) loaded(k viewKey, id string) bool {
	if k.contact == "" {
		return m.timeline.entries[id] != nil
	}
	t := m.contacts.threads[k.contact]
	if t == nil {
		return false
	}
	return slices.ContainsFunc(m.tabRows(k, t), func(v protocol.ContactMessageView) bool { return v.Direction == "in" && v.ID == id })
}

// waitingKey is the conversation of a waiting room; the zero key for one
// this chat doesn't list.
func (m *Model) waitingKey(r protocol.RoomWaiting) viewKey {
	if r.Contact == "" {
		return roomKey(r.Room)
	}
	return m.listedTab(r.Contact, r.Room)
}

// waitingElsewhere are the rooms that wait outside conversation k.
func (m *Model) waitingElsewhere(k viewKey) []protocol.RoomWaiting {
	return slices.DeleteFunc(slices.Clone(m.waiting.list), func(r protocol.RoomWaiting) bool { return m.waitingKey(r) == k })
}

// addedTo: the room of key k is one the person was added to and hasn't
// seen.
func (m *Model) addedTo(k viewKey) bool {
	return slices.ContainsFunc(m.waiting.list, func(r protocol.RoomWaiting) bool { return r.AddedAt != nil && m.waitingKey(r) == k })
}

// waitingShown is how many rooms a card with several names.
const waitingShown = 3

// waitingCard is the one card of what waits elsewhere, nil for nothing.
func (m *Model) waitingCard(k viewKey) []string {
	rooms := m.waitingElsewhere(k)
	if len(rooms) == 0 {
		return nil
	}
	if len(rooms) == 1 {
		return m.oneRoomCard(rooms[0])
	}
	return m.manyRoomsCard(rooms)
}

func (m *Model) oneRoomCard(r protocol.RoomWaiting) []string {
	name, footer := "# "+safe(r.Room), "Ctrl+G "+safe(r.Room)
	if r.Tags == 0 {
		return m.frameCard("New room: "+name, []string{m.addedLine(r)}, footer)
	}
	line := m.taggedLine(r)
	if r.Tags == 1 {
		line += " at " + clockOrDay(*r.Since)
	} else {
		line += " since " + clockOrDay(*r.Since)
	}
	return m.frameCard(name+" waits for you", []string{line}, footer)
}

// manyRoomsCard names the rooms with the most tags, then how many more,
// and the new rooms on one line.
func (m *Model) manyRoomsCard(rooms []protocol.RoomWaiting) []string {
	var tagged, added []protocol.RoomWaiting
	for _, r := range rooms {
		if r.Tags > 0 {
			tagged = append(tagged, r)
		} else {
			added = append(added, r)
		}
	}
	slices.SortStableFunc(tagged, func(a, b protocol.RoomWaiting) int { return b.Tags - a.Tags })
	shown := tagged[:min(len(tagged), waitingShown)]
	width := 0
	for _, r := range shown {
		width = max(width, len(r.Room))
	}
	var lines []string
	for _, r := range shown {
		lines = append(lines, fmt.Sprintf("# %-*s  %s", width, safe(r.Room), m.taggedLine(r)))
	}
	if more := len(tagged) - len(shown); more > 0 {
		lines = append(lines, mutedStyle.Render(fmt.Sprintf("and %d more, marked ! in the list", more)))
	}
	if len(added) > 0 {
		lines = append(lines, mutedStyle.Render(newRoomsLine(added)))
	}
	title := plural(len(rooms), "room") + " wait for you"
	if len(tagged) == 0 {
		title = "You're in " + plural(len(rooms), "new room")
	}
	return m.frameCard(title, lines, "Ctrl+G and the room's name")
}

// newRoomsLine is "New rooms: # events, # hiring and 4 more".
func newRoomsLine(rooms []protocol.RoomWaiting) string {
	var names []string
	for _, r := range rooms[:min(len(rooms), waitingShown)] {
		names = append(names, "# "+safe(r.Room))
	}
	head := "New rooms: "
	if len(rooms) == 1 {
		head = "New room: "
	}
	line := head + strings.Join(names, ", ")
	if more := len(rooms) - len(names); more > 0 {
		line += fmt.Sprintf(" and %d more", more)
	}
	return line
}

// taggedLine is "claude-1 tagged you", with the number of posts over one.
func (m *Model) taggedLine(r protocol.RoomWaiting) string {
	line := m.taggers(r.By) + " tagged you"
	if r.Tags > 1 {
		line += " in " + plural(r.Tags, "post")
	}
	return line
}

// taggers names who tagged: one, two, or the first and how many others.
func (m *Model) taggers(by []protocol.RoomTagger) string {
	var names []string
	for _, t := range by {
		names = append(names, m.taggerName(t))
	}
	switch len(names) {
	case 0:
		return "Someone here"
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return fmt.Sprintf("%s and %d others", names[0], len(names)-1)
}

// taggerName is an agent of one's own by its ID, another person's as
// "Morgan's claude-1" where the owner is known, and a machine's person by
// their name, else the machine's.
func (m *Model) taggerName(t protocol.RoomTagger) string {
	owner := ""
	if t.Contact != "" {
		if p, ok := m.rosterPerson(t.Contact); ok {
			owner = m.otherOwner(t.Contact, p.Name)
		}
	}
	switch {
	case t.Agent != "" && owner != "":
		return owner + "'s " + safe(t.Agent)
	case t.Agent != "":
		return safe(t.Agent)
	case owner != "":
		return owner
	case t.Contact == "":
		return "You"
	}
	c, _ := m.contact(t.Contact)
	return safe(navMachineName(c))
}

// addedLine is "You were added · 13:05 · on alex-mac". The host doesn't say
// who added you, so nobody is named.
func (m *Model) addedLine(r protocol.RoomWaiting) string {
	c, _ := m.contact(r.Contact)
	return "You were added · " + clockOrDay(*r.AddedAt) + mutedStyle.Render(" · on "+safe(navMachineName(c)))
}

// clockOrDay is the time today, else the day and time: "13:05", "Mon 17:52".
func clockOrDay(at time.Time) string {
	at = at.Local()
	now := time.Now()
	if at.YearDay() == now.YearDay() && at.Year() == now.Year() {
		return at.Format("15:04")
	}
	if now.Sub(at) < 6*24*time.Hour {
		return at.Format("Mon 15:04")
	}
	return at.Format("2 Jan 15:04")
}

// waitingReminder is the footer's "!3 wait in # launch", when nothing waits
// for an acknowledgment in the open room itself.
func (m *Model) waitingReminder() string {
	if m.conv.selected.isRoom() && m.ackCount() != "" {
		return ""
	}
	tags, rooms := 0, 0
	name := ""
	for _, r := range m.waitingElsewhere(m.conv.selected) {
		if r.Tags > 0 {
			tags, rooms, name = tags+r.Tags, rooms+1, "# "+safe(r.Room)
		}
	}
	if rooms == 0 {
		return ""
	}
	if rooms > 1 {
		name = plural(rooms, "room")
	}
	verb := "wait"
	if tags == 1 {
		verb = "waits"
	}
	return bandWarn.Render(fmt.Sprintf("!%s %s in %s", thousands(tags), verb, name)) + bandMuted.Render(" · Ctrl+G go to")
}

// hostedRoomHead is the head of a room on another machine: that you're in
// it, since when, and who from here is.
func (m *Model) hostedRoomHead(k viewKey) []string {
	i := slices.IndexFunc(m.hosted[k.contact].Rooms, func(r protocol.HostedRoom) bool { return r.Room == k.room && r.Gen == k.hostGen })
	if i < 0 || !m.current(k) {
		return nil
	}
	since, err := time.Parse(time.RFC3339Nano, m.hosted[k.contact].Rooms[i].Since)
	if err != nil {
		return nil
	}
	c, _ := m.contact(k.contact)
	lines := []string{"You were added · " + clockOrDay(since)}
	if agents := m.roomAgentsHere(k); len(agents) > 0 {
		lines = append(lines, "Your agents in it: "+safe(strings.Join(agents, ", ")))
	}
	lines[len(lines)-1] += mutedStyle.Render(" · on " + safe(navMachineName(c)))
	return m.frameCard("You're in # "+safe(k.room), lines, "/rooms leave "+safe(k.room))
}
