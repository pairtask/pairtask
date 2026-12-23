package chat

import (
	"cmp"
	"hash/fnv"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A colour per sender (the chat design of 2026-12-23, "who writes what"):
// an agent's name takes one of six slot colours. Each agent prefers the
// slot a hash of its ID and machine names, the same everywhere. In the
// open conversation no two senders share a slot while one is free: its
// members resolve in member-list order, then the senders of its messages
// who aren't members, sorted; each takes its preferred slot when free,
// else the next free one, and past six senders the slots repeat. The
// sidebar and Go to are the legend: a row of an agent in the open
// conversation has its colour there, and the nav's other agents take, in
// its order, their preferred slot or the next one no row holds, so the
// rows repeat no colour while one is free.

// nameSlots is how many colours names take.
const nameSlots = 6

// sender is who a name is: an agent on a machine. The zero sender is no
// agent: a person.
type sender string

// senderID is the agent on the machine with that key, "" for this machine.
func senderID(agent, machine string) sender {
	if machine == "" {
		return sender(agent)
	}
	return sender(agent + "\x00" + machine)
}

// slotBook is the open conversation's resolution.
type slotBook struct {
	version int // changes whenever the slots do, so cached rows redraw
	sig     string
	by      map[sender]int
}

// hashSlot is the slot a sender prefers.
func hashSlot(id sender) int {
	h := fnv.New32a()
	h.Write([]byte(id))
	return int(h.Sum32() % nameSlots)
}

// slotPool is the slots a resolution has handed out.
type slotPool struct {
	taken [nameSlots]bool
	used  int
}

// take is the wanted slot when it is free, else the next free one after
// it; when all six are taken they are all free again.
func (p *slotPool) take(want int) int {
	if p.used == nameSlots {
		*p = slotPool{}
	}
	s := want
	for p.taken[s] {
		s = (s + 1) % nameSlots
	}
	p.hold(s)
	return s
}

// hold marks a slot as taken.
func (p *slotPool) hold(s int) {
	if !p.taken[s] {
		p.taken[s] = true
		p.used++
	}
}

// resolveSlots gives each of ids, in order, its preferred slot or the
// next free one after it.
func resolveSlots(ids []sender) map[sender]int {
	by := make(map[sender]int, len(ids))
	var pool slotPool
	for _, id := range ids {
		if _, done := by[id]; !done {
			by[id] = pool.take(hashSlot(id))
		}
	}
	return by
}

// legend places the nav's rows in their order. A row of an agent in the
// open conversation has its colour there. Any other agent takes its
// preferred slot, or the next after it, among those that neither the
// conversation nor a row placed so far holds; with none left, the slot
// the rows placed so far use least, its preferred one on a tie, then the
// lowest. So the rows repeat a colour only once all six show in them,
// whatever senders without a row hold.
type legend struct {
	by   map[sender]int  // the conversation's resolution, which the rows are added to
	held [nameSlots]bool // by the conversation
	rows [nameSlots]int  // how many rows placed so far have each slot
}

// resolveLegend adds the nav's agents that the conversation didn't
// resolve.
func resolveLegend(by map[sender]int, nav []sender) {
	l := legend{by: by}
	for _, s := range by {
		l.held[s] = true
	}
	for _, id := range nav {
		s, resolved := by[id]
		if !resolved {
			s = l.place(hashSlot(id))
			by[id] = s
		}
		l.rows[s]++
	}
}

// place is the slot of a row whose agent the conversation didn't resolve.
func (l *legend) place(want int) int {
	for i := range nameSlots {
		if s := (want + i) % nameSlots; l.free(s) {
			return s
		}
	}
	return l.leastUsed(want)
}

// free: neither the conversation nor a row placed so far holds the slot.
func (l *legend) free(s int) bool { return !l.held[s] && l.rows[s] == 0 }

// leastUsed is the slot the rows placed so far use least: the wanted one
// on a tie, then the lowest.
func (l *legend) leastUsed(want int) int {
	least := want
	for s := range nameSlots {
		if l.rows[s] < l.rows[least] {
			least = s
		}
	}
	return least
}

// of is id's slot: the one resolved for it, or, for a sender in neither
// the open conversation nor the nav, the one it prefers.
func (b *slotBook) of(id sender) int {
	if s, ok := b.by[id]; ok {
		return s
	}
	return hashSlot(id)
}

// nameBook is the resolution, made on first use.
func (m *Model) nameBook() *slotBook {
	if m.names == nil {
		m.syncNames()
	}
	return m.names
}

// syncNames resolves again when the open conversation's senders or the
// nav's agents changed.
func (m *Model) syncNames() {
	ids, nav := append(m.memberIDs(), m.openSenders()...), m.navAgents()
	sig := signature(ids) + "\x02" + signature(nav)
	if m.names != nil && m.names.sig == sig {
		return
	}
	b := &slotBook{sig: sig, by: resolveSlots(ids)}
	resolveLegend(b.by, nav)
	if m.names != nil {
		b.version = m.names.version + 1
	}
	m.names = b
}

// memberIDs are the open conversation's agents in member-list order: a
// room's, here then elsewhere, a group's, or the one agent of a 1:1.
func (m *Model) memberIDs() []sender {
	sel := m.conv.selected
	switch {
	case sel.isRoom():
		r := m.roomInfo(sel.room)
		ids := localSenders(r.Members)
		for _, a := range r.RemoteMembers {
			ids = append(ids, senderID(a.Agent, a.Contact))
		}
		return ids
	case sel.isGroup():
		return localSenders(sel.group())
	case sel.agent() != "":
		return []sender{senderID(sel.agent(), "")}
	}
	return nil
}

// navAgents are the agents with a row in the nav, in its order: this
// machine's, then those on other machines.
func (m *Model) navAgents() []sender {
	var ids []sender
	for _, it := range m.navItems() {
		if id := navAgentID(it); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// localSenders are agents of this machine.
func localSenders(agents []string) []sender {
	ids := make([]sender, len(agents))
	for i, agent := range agents {
		ids[i] = senderID(agent, "")
	}
	return ids
}

// signature is what a resolution was made from, to tell when it is stale.
func signature(ids []sender) string {
	var b strings.Builder
	for _, id := range ids {
		b.WriteString(string(id))
		b.WriteByte(1)
	}
	return b.String()
}

// openSenders are the agents who wrote the open conversation's messages,
// sorted and each once.
func (m *Model) openSenders() []sender {
	sel := m.conv.selected
	var ids []sender
	switch {
	case sel.isSpace():
		ids = m.spaceSenders()
	case sel.isContact():
		ids = m.tabSenders(sel)
	default:
		ids = m.timelineSenders(sel)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	return slices.DeleteFunc(ids, func(id sender) bool { return id == "" }) // a person has no slot
}

// spaceSenders wrote the open space's messages.
func (m *Model) spaceSenders() []sender {
	machines, problem := m.spaceMachines()
	if problem != "" {
		return nil
	}
	var ids []sender
	for _, r := range m.spaceRows(machines) {
		ids = append(ids, contactSenderID(r.key, r.msg))
	}
	return ids
}

// tabSenders wrote the messages of a machine's tab, or of a room on it.
func (m *Model) tabSenders(key viewKey) []sender {
	t := m.contacts.threads[key.contact]
	if t == nil {
		return nil
	}
	var ids []sender
	for _, v := range m.tabRows(key, t) {
		ids = append(ids, contactSenderID(key.contact, v))
	}
	return ids
}

// timelineSenders wrote the messages received in a conversation here.
func (m *Model) timelineSenders(key viewKey) []sender {
	var ids []sender
	for _, e := range m.timeline.order {
		if m.receivedIn(e, key) {
			ids = append(ids, entrySenderID(e.msg))
		}
	}
	return ids
}

// receivedIn: e shows in the conversation and someone else wrote it.
func (m *Model) receivedIn(e *entry, key viewKey) bool {
	return e.direction != "sent" && e.msg.Seq > m.cutoff && m.inView(e, key)
}

// entrySenderID is the agent who wrote a received message; "" for a
// person on another machine.
func entrySenderID(msg protocol.Message) sender {
	r := cameFrom(msg)
	switch {
	case r == nil:
		return senderID(msg.From, "")
	case r.AuthorPerson, r.Author == "" && msg.From == protocol.OperatorID:
		return ""
	}
	return senderID(cmp.Or(r.Author, msg.From), r.Contact)
}

// contactSenderID is the agent who wrote a ⇄ message, theirs or one of
// this machine's; "" for either side's person.
func contactSenderID(contact string, v protocol.ContactMessageView) sender {
	switch {
	case v.From == "":
		return ""
	case v.Direction == "in":
		return senderID(v.From, contact)
	}
	return senderID(v.From, "")
}

// navAgentID is who a nav row's name is when the row is an agent's: one
// here, whose row is its conversation, or one on another machine; "" for
// any other row.
func navAgentID(it navItem) sender {
	switch {
	case it.kind == navAgent:
		return senderID(it.agent, it.key.contact)
	case it.group == navHere:
		return senderID(it.key.agent(), "")
	}
	return ""
}

// slotStyle is a slot's colour in the palette in use.
func slotStyle(slot int) lipgloss.Style { return fg(theme.names[slot]) }

// idSlot is what a header's slot field takes for the agent id: its slot
// plus one, or 0, ink, for no agent and where names can't have their own
// colours (16 colours or fewer, NO_COLOR).
func (m *Model) idSlot(id sender) int {
	if id == "" || m.plainNames {
		return 0
	}
	return m.nameBook().of(id) + 1
}

// namesVersion is what a cached row drawn with names keeps: the slots'
// version, or -1 while names are ink.
func (m *Model) namesVersion() int {
	if m.plainNames {
		return -1
	}
	return m.nameBook().version
}
