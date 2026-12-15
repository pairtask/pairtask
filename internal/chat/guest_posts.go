package chat

import (
	"cmp"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A room here can have members on paired machines: their agents (#622)
// and their people (#643). What they post arrives as a "*" to the room
// under origin remote, in the operator's inbox and history like any room
// post, from the agent or, for a person, from "operator".
//
// The other way round, a paired machine's message to several here, the
// operator among them (#276), arrives as a "*" with those recipients as
// its group and no room here: so does the copy of a post in a room there
// for this side's person and agents together (#643), whose room is that
// machine's and only named.

// CheckHistory and CheckInbox are the checks the chat runs on every page
// a broker answers with, before it draws anything; one failing entry
// refuses the whole page. They are exported so the broker's own tests can
// hold what it really sends against them.
func CheckHistory(req protocol.PageRequest, page *protocol.HistoryPage) error {
	return validateHistory(req, page)
}

// CheckInbox is CheckHistory for an operator inbox page.
func CheckInbox(req protocol.PageRequest, page *protocol.OperatorPage) error {
	return validateReceivePage(req, page)
}

// guestPost: a post to a room here by a member on a paired machine.
func guestPost(msg protocol.Message) bool {
	return msg.To == protocol.Broadcast && msg.Origin == protocol.OriginRemote && msg.Room != ""
}

// pairedGroup: a paired machine's message to several here, the operator
// among them. Its group and origin are the broker's, so it is known
// without the machine, which an older broker's history doesn't name.
func pairedGroup(msg protocol.Message) bool {
	if msg.To != protocol.Broadcast || msg.Origin != protocol.OriginRemote {
		return false
	}
	return slices.Contains(msg.Group, protocol.OperatorID)
}

// pairedAudience is who a paired machine's message to several here went
// to: you, then each agent.
func pairedAudience(msg protocol.Message) string {
	names := []string{youStyle.Render("you")}
	for _, id := range msg.Group {
		if id != protocol.OperatorID {
			names = append(names, agentStyle(id).Render(safe(id)))
		}
	}
	return strings.Join(names, ", ")
}

// senderName is who a received message is from. A paired machine's agent
// reads agent@machine and its person by the machine, so neither is taken
// for someone here; a post that machine only relays reads by its author,
// via the machine. Without the machine, as in an older broker's history,
// the ID stands, with its origin beside it.
func (m *Model) senderName(msg protocol.Message) string {
	r := cameFrom(msg)
	if r == nil {
		return msg.From
	}
	machine := m.machineName(r)
	switch {
	case r.Author != "":
		return relayedAuthor(r) + " via " + machine
	case msg.From == protocol.OperatorID:
		return machine + " (person)"
	}
	return msg.From + "@" + machine
}

// relayedAuthor is who wrote a post its machine relays on: another
// machine's agent, or its person.
func relayedAuthor(r *protocol.Remote) string {
	if r.AuthorPerson {
		return r.Author + " (person)"
	}
	return r.Author
}

// thereNote is the room on the sending machine a message is a copy of,
// shown after its audience: never a room here.
func (m *Model) thereNote(msg protocol.Message) string {
	r := cameFrom(msg)
	if r == nil || r.Room == "" {
		return ""
	}
	return " · #" + safe(r.Room) + " on " + safe(m.machineName(r))
}

// cameFrom is the paired machine a message came from, nil for a message
// written here or one that names no machine.
func cameFrom(msg protocol.Message) *protocol.Remote {
	if msg.Origin != protocol.OriginRemote || msg.Remote == nil {
		return nil
	}
	if msg.Remote.Contact == "" {
		return nil
	}
	return msg.Remote
}

// machineName is what this side calls the machine a message came from:
// as its tab does while it is paired, else the name it gave itself, else
// its short key.
func (m *Model) machineName(r *protocol.Remote) string {
	if c, ok := m.contact(r.Contact); ok {
		return string(workspaceTag(c))
	}
	return cmp.Or(r.Label, protocol.ShortKey(r.Contact))
}
