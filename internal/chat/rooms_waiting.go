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
	seen     map[viewKey]protocol.RoomWaiting // what the broker took as seen, so each is told once
	telling  *seenRoom                        // the report on its way
	held     bool                             // a report failed: none is sent until something changes
}

// seenRoom is a report of what was seen in conversation key.
type seenRoom struct {
	key  viewKey
	room protocol.RoomWaiting
}

// waitingFollowUp reads what waits again once it is stale, and reports the
// room now in front of the person as seen.
func (m *Model) waitingFollowUp() tea.Cmd {
	switch {
	case !m.ready(), m.waiting.inFlight, !m.session.HasCapability(protocol.CapabilityRoomsWaiting):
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

// waitingResult keeps the answer, and what was reported seen once the
// broker took it. A request that failed leaves what was shown and is made
// again when something changes.
func (m *Model) waitingResult(_ pendingRequest, resp protocol.Message) tea.Cmd {
	w := &m.waiting
	told := w.telling
	w.inFlight, w.telling = false, nil
	if resp.RoomsWaiting == nil {
		w.held = w.held || told != nil
		return nil
	}
	w.list, w.held = resp.RoomsWaiting.Rooms, false
	if told != nil {
		if w.seen == nil {
			w.seen = map[viewKey]protocol.RoomWaiting{}
		}
		w.seen[told.key] = told.room
	}
	return nil
}

// seenNow is the report for the open room, when it waits and is shown at
// its newest posts: that you were added, and its tags once the newest of
// them is loaded there. Each is reported once.
func (m *Model) seenNow() (protocol.Message, bool) {
	k := m.conv.selected
	if m.waiting.held || !m.atNewest() {
		return protocol.Message{}, false
	}
	i := slices.IndexFunc(m.waiting.list, m.waitsIn(k))
	if i < 0 {
		return protocol.Message{}, false
	}
	r := m.waiting.list[i]
	if !m.loaded(k, r.ThroughID) {
		r.Through = 0 // that post isn't here yet: its tag goes on waiting
	}
	if told := m.waiting.seen[k]; r.Through <= told.Through && sameAddition(r, told) {
		return protocol.Message{}, false
	}
	m.waiting.telling = &seenRoom{k, r}
	return protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpSeen, Room: r.Room, ContactKey: r.Contact, Seq: r.Through, RoomGen: r.Gen, ContactEpoch: r.Pairing}, true
}

// sameAddition: r tells of no addition, or of the one told already.
func sameAddition(r, told protocol.RoomWaiting) bool {
	if r.Gen == 0 {
		return true
	}
	return r.Gen == told.Gen && r.Pairing == told.Pairing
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

// waitsIn matches the waiting room whose conversation is k: none for a
// conversation that is no room, nor for a room this chat doesn't list yet.
func (m *Model) waitsIn(k viewKey) func(protocol.RoomWaiting) bool {
	return func(r protocol.RoomWaiting) bool {
		if r.Contact == "" {
			return k.isRoom() && k == roomKey(r.Room)
		}
		return k.isHosted() && k == m.listedTab(r.Contact, r.Room)
	}
}

// waitingElsewhere are the rooms that wait outside conversation k.
func (m *Model) waitingElsewhere(k viewKey) []protocol.RoomWaiting {
	return slices.DeleteFunc(slices.Clone(m.waiting.list), m.waitsIn(k))
}

// markWaiting marks a room's row with what waits in it: at least its tags,
// also those not loaded here yet, and "new" for a room the person was added
// to and doesn't have open.
func (m *Model) markWaiting(it navItem) navItem {
	if i := slices.IndexFunc(m.waiting.list, m.waitsIn(it.key)); i >= 0 {
		r := m.waiting.list[i]
		it.needs, it.added = max(it.needs, r.Tags), r.AddedAt != nil && !it.view.Selected
	}
	return it
}

// waitingShown is how many rooms a card names.
const waitingShown = 3

// waitingCard is the one card of what waits elsewhere, nil for nothing. A
// room waits when a post there tags you; one you were only added to is
// news, told below those.
func (m *Model) waitingCard(k viewKey) []string {
	rooms := m.waitingElsewhere(k)
	added := slices.DeleteFunc(slices.Clone(rooms), hasTags)
	tagged := slices.DeleteFunc(rooms, func(r protocol.RoomWaiting) bool { return !hasTags(r) })
	switch len(tagged) {
	case 0:
		return m.addedCard(added)
	case 1:
		return m.oneRoomCard(tagged[0], added)
	}
	lines := append(m.taggedRooms(tagged), newRoomsLine(added)...)
	return m.frameCard(plural(len(tagged), "room")+" wait for you", lines, "Ctrl+G and the room's name")
}

func hasTags(r protocol.RoomWaiting) bool { return r.Tags > 0 }

// addedCard is only news: rooms you were added to.
func (m *Model) addedCard(added []protocol.RoomWaiting) []string {
	switch len(added) {
	case 0:
		return nil
	case 1:
		name := safe(added[0].Room)
		return m.frameCard("New room: # "+name, []string{m.addedLine(added[0])}, "Ctrl+G "+name)
	}
	return m.frameCard("You're in "+plural(len(added), "new room"), newRoomsLine(added), "Ctrl+G and the room's name")
}

func (m *Model) oneRoomCard(r protocol.RoomWaiting, added []protocol.RoomWaiting) []string {
	when := " since "
	if r.Tags == 1 {
		when = " at "
	}
	lines := append([]string{m.taggedLine(r) + when + clockOrDay(*r.Since)}, newRoomsLine(added)...)
	return m.frameCard("# "+safe(r.Room)+" waits for you", lines, "Ctrl+G "+safe(r.Room))
}

// taggedRooms are the rooms with the most tags, a line each, then how many
// more there are and where to see them.
func (m *Model) taggedRooms(tagged []protocol.RoomWaiting) []string {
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
	where := " · Ctrl+G shows them"
	if m.sidebarShown() {
		where = ", marked ! in the list"
	}
	if more := len(tagged) - len(shown); more > 0 {
		lines = append(lines, mutedStyle.Render(fmt.Sprintf("and %d more", more)+where))
	}
	return lines
}

// newRoomsLine is "New rooms: # events, # hiring, # legal and 4 more", as
// the one line it takes; none for no rooms.
func newRoomsLine(rooms []protocol.RoomWaiting) []string {
	if len(rooms) == 0 {
		return nil
	}
	var names []string
	for _, r := range rooms[:min(len(rooms), waitingShown)] {
		names = append(names, "# "+safe(r.Room))
	}
	line := "New rooms: "
	if len(rooms) == 1 {
		line = "New room: "
	}
	line += strings.Join(names, ", ")
	if more := len(rooms) - len(names); more > 0 {
		line += fmt.Sprintf(" and %d more", more)
	}
	return []string{mutedStyle.Render(line)}
}

// taggedLine is "claude-1 tagged you", with the number of posts over one,
// or "You're tagged in 3 posts" where nobody is known.
func (m *Model) taggedLine(r protocol.RoomWaiting) string {
	who := m.taggers(r.By)
	if who == "" {
		return "You're tagged in " + plural(r.Tags, "post")
	}
	line := who + " tagged you"
	if r.Tags > 1 {
		line += " in " + plural(r.Tags, "post")
	}
	return line
}

// taggers names who tagged: one, two, or the first and how many others; ""
// for nobody known.
func (m *Model) taggers(by []protocol.RoomTagger) string {
	var names []string
	for _, t := range by {
		if name := m.taggerName(t); name != "" {
			names = append(names, name)
		}
	}
	if len(names) > 2 {
		return fmt.Sprintf("%s and %d others", names[0], len(names)-1)
	}
	return strings.Join(names, " and ")
}

// taggerName is an agent of one's own by its ID, another person's as
// "Morgan's claude-1" where the owner is known, and a machine's person by
// their name, else the machine's. One's own posts never tag oneself.
func (m *Model) taggerName(t protocol.RoomTagger) string {
	owner := m.taggerOwner(t.Contact)
	switch {
	case t.Agent != "" && owner != "":
		return owner + "'s " + safe(t.Agent)
	case t.Agent != "":
		return safe(t.Agent)
	case owner != "" || t.Contact == "":
		return owner
	}
	c, _ := m.contact(t.Contact)
	return safe(navMachineName(c))
}

// taggerOwner is the other person a machine belongs to, "" for this
// workspace, one's own machine or an owner nobody told.
func (m *Model) taggerOwner(contact string) string {
	p, ok := m.rosterPerson(contact)
	if contact == "" || !ok {
		return ""
	}
	return m.otherOwner(contact, p.Name)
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
	tags, name := m.tagsElsewhere()
	switch {
	case tags == 0, m.conv.selected.isRoom() && m.ackCount() != "":
		return ""
	}
	verb := "wait"
	if tags == 1 {
		verb = "waits"
	}
	return bandWarn.Render(fmt.Sprintf("!%s %s in %s", thousands(tags), verb, name)) + bandMuted.Render(" · Ctrl+G go to")
}

// tagsElsewhere counts the tags outside the open conversation, and names
// where: the one room, or how many.
func (m *Model) tagsElsewhere() (tags int, where string) {
	rooms := 0
	for _, r := range m.waitingElsewhere(m.conv.selected) {
		if hasTags(r) {
			tags, rooms, where = tags+r.Tags, rooms+1, "# "+safe(r.Room)
		}
	}
	if rooms > 1 {
		where = plural(rooms, "room")
	}
	return tags, where
}

// hostedRoomStart is where you joined a room on another machine, above its
// first post here; nothing while older posts aren't loaded.
func (m *Model) hostedRoomStart(k viewKey, t *contactThread) []renderLine {
	if !k.isHosted() || t.more {
		return nil
	}
	head := m.hostedRoomHead(k)
	if head == nil {
		return nil
	}
	return append([]renderLine{{}}, plainRows(head)...)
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
	lines := []string{"You were added · " + clockOrDay(since) + mutedStyle.Render(" · on "+safe(navMachineName(c)))}
	if agents := m.roomAgentsHere(k); len(agents) > 0 {
		lines = append(lines, "Your agents in it: "+safe(strings.Join(agents, ", ")))
	}
	return m.frameCard("You're in # "+safe(k.room), lines, "/rooms leave "+safe(k.room))
}
