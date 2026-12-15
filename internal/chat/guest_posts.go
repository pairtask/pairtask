package chat

import (
	"cmp"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A room here can have members on paired machines: their agents (#622)
// and their people (#643). What they post arrives as a "*" to the room
// under origin remote, in the operator's inbox and history like any room
// post, from the agent or, for a person, from "operator".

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

// senderName is who a received message is from. A paired machine's agent
// reads agent@machine and its person by the machine, so neither is taken
// for someone here. Without the machine, as in an older broker's history,
// the ID stands, with its origin beside it.
func (m *Model) senderName(msg protocol.Message) string {
	r := msg.Remote
	if msg.Origin != protocol.OriginRemote || r == nil || r.Contact == "" {
		return msg.From
	}
	machine := m.machineName(r)
	if msg.From == protocol.OperatorID {
		return machine + " (person)"
	}
	return msg.From + "@" + machine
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
