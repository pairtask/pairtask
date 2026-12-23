package chat

import (
	"cmp"
	"hash/fnv"
	"maps"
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
// else the next free one. Past six senders the slots repeat. The sidebar
// and Go to show the open conversation's result for the agents in it and
// the preferred slot for the others, so they agree with the messages on
// screen.

// nameSlots is how many colours names take.
const nameSlots = 6

// senderID is who a name is: the agent and its machine's key, "" for this
// machine.
func senderID(agent, machine string) string {
	if machine == "" {
		return agent
	}
	return agent + "\x00" + machine
}

// slotBook is the open conversation's resolution.
type slotBook struct {
	version int // changes whenever the slots do, so cached rows redraw
	sig     string
	by      map[string]int
}

// hashSlot is the slot a sender prefers.
func hashSlot(id string) int {
	h := fnv.New32a()
	h.Write([]byte(id))
	return int(h.Sum32() % nameSlots)
}

// resolveSlots gives each of ids, in order, its preferred slot or the
// next free one after it; when all six are taken they are all free again.
func resolveSlots(ids []string) map[string]int {
	by := make(map[string]int, len(ids))
	var taken [nameSlots]bool
	used := 0
	for _, id := range ids {
		if _, done := by[id]; done {
			continue
		}
		if used == nameSlots {
			taken, used = [nameSlots]bool{}, 0
		}
		s := hashSlot(id)
		for taken[s] {
			s = (s + 1) % nameSlots
		}
		taken[s], by[id] = true, s
		used++
	}
	return by
}

// of is id's slot: the open conversation's, or the one it prefers.
func (b *slotBook) of(id string) int {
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

// syncNames resolves again when the open conversation's senders changed.
func (m *Model) syncNames() {
	ids := append(m.memberIDs(), m.openSenders()...)
	sig := strings.Join(ids, "\x01")
	if m.names != nil && m.names.sig == sig {
		return
	}
	b := &slotBook{sig: sig, by: resolveSlots(ids)}
	if m.names != nil {
		b.version = m.names.version + 1
	}
	m.names = b
}

// memberIDs are the open conversation's agents in member-list order: a
// room's, here then elsewhere, a group's, or the one agent of a 1:1.
func (m *Model) memberIDs() []string {
	sel := m.conv.selected
	switch {
	case sel.isRoom():
		r := m.roomInfo(sel.room)
		ids := make([]string, 0, len(r.Members)+len(r.RemoteMembers))
		for _, id := range r.Members {
			ids = append(ids, senderID(id, ""))
		}
		for _, a := range r.RemoteMembers {
			ids = append(ids, senderID(a.Agent, a.Contact))
		}
		return ids
	case sel.isGroup():
		return sel.group()
	case sel.agent() != "":
		return []string{sel.agent()}
	}
	return nil
}

// openSenders are the agents who wrote the open conversation's messages,
// sorted and each once.
func (m *Model) openSenders() []string {
	sel := m.conv.selected
	seen := map[string]bool{}
	switch {
	case sel.isSpace():
		if machines, problem := m.spaceMachines(); problem == "" {
			for _, r := range m.spaceRows(machines) {
				seen[contactSenderID(r.key, r.msg)] = true
			}
		}
	case sel.isContact():
		if t := m.contacts.threads[sel.contact]; t != nil {
			for _, v := range m.tabRows(sel, t) {
				seen[contactSenderID(sel.contact, v)] = true
			}
		}
	default:
		for _, e := range m.timeline.order {
			if e.msg.Seq > m.cutoff && e.direction != "sent" && m.inView(e, sel) {
				seen[entrySenderID(e.msg)] = true
			}
		}
	}
	delete(seen, "")
	return slices.Sorted(maps.Keys(seen))
}

// entrySenderID is the agent who wrote a received message; "" for a
// person on another machine.
func entrySenderID(msg protocol.Message) string {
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
func contactSenderID(contact string, v protocol.ContactMessageView) string {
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
func navAgentID(it navItem) string {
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
func (m *Model) idSlot(id string) int {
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
