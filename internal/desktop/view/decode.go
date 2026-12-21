package view

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Self is this Mac as whoami says it.
type Self struct {
	Identity string `json:"identity"`
	Name     string `json:"name"`
	Paused   bool   `json:"paused,omitempty"`
}

// Conversation is check_inbox's entry for one machine: its messages,
// newest first, its agents and what this Mac shares with it.
type Conversation struct {
	Contact   string   `json:"contact"`
	Name      string   `json:"name"`
	Directory []string `json:"directory,omitempty"`
	Shared    []string `json:"shared,omitempty"`
	Unread    int      `json:"unread"`
	Fresh     bool     `json:"fresh"`
	Warning   string   `json:"warning,omitempty"`
	Load      *struct {
		Waiting int `json:"waiting"`
		Limit   int `json:"limit"`
	} `json:"inbox,omitempty"`
	Held *struct {
		Queued int        `json:"queued"`
		Since  *time.Time `json:"since"`
	} `json:"held,omitempty"`
	Messages []protocol.ContactMessageView `json:"messages"`
}

// Space is one of pairbook_spaces' pins.
type Space struct {
	Space string `json:"space"`
	Name  string `json:"name,omitempty"`
}

// Book is what the Pairbook reads said: the spaces, each space's members as
// pairbook_members answered (raw, for the machines and people in them),
// and the reads that failed.
type Book struct {
	Spaces  []Space                    `json:"spaces"`
	Members map[string]json.RawMessage `json:"members"`
	Failed  bool                       `json:"failed,omitempty"`
	// Stale are the spaces whose members are as last read: this read of
	// them failed.
	Stale map[string]bool `json:"stale,omitempty"`
}

// PeerInputs is everything the detail of one machine is made from. A nil
// per-key read is one not answered yet: its section is busy.
type PeerInputs struct {
	Key      string
	Self     Self
	Contact  *protocol.PairingContactView
	Contacts []protocol.PairingContactView
	Book     Book
	Inbox    *Conversation
	Inboxes  []Conversation  // every conversation check_inbox answered, for the session
	Agents   json.RawMessage // agents_status; nil when it couldn't be read
	Clients  []Client        // the window's agent_clients list
	Rooms    json.RawMessage
	Keys     json.RawMessage
	Files    json.RawMessage
	Failed   []string // tools whose read failed this time
	ReadAt   time.Time
	// Lent: a failed read was filled from the session's last good one.
	Lent bool
	// Unbound: this Mac's identity is unknown, or its reads disagree on
	// it, so nothing kept may be lent to or kept from this read.
	Unbound bool
}

// toolAnswers is the wire shape of what the tools answered: by tool name,
// a per-key tool's answers by "tool:key" (or, for rooms, "hosted:key").
type toolAnswers struct {
	Whoami     *Self `json:"whoami"`
	PairStatus *struct {
		Identity string                        `json:"identity"`
		Contacts []protocol.PairingContactView `json:"contacts"`
	} `json:"pair_status"`
	PairbookSpaces *struct {
		Spaces []Space `json:"spaces"`
	} `json:"pairbook_spaces"`
	PairbookMembers map[string]json.RawMessage `json:"pairbook_members"`
	CheckInbox      *struct {
		Conversations []Conversation `json:"conversations"`
	} `json:"check_inbox"`
	AgentsStatus json.RawMessage            `json:"agents_status"`
	AgentClients []Client                   `json:"agent_clients"`
	Rooms        map[string]json.RawMessage `json:"rooms"`
	PersonKeys   map[string]json.RawMessage `json:"person_keys"`
	Files        map[string]json.RawMessage `json:"files"`
}

// DecodePeerInputs reads the tools' answers for key, as the view process
// collects them and as the parity fixtures hold them: the one decoder for
// both, so the code under test is the code that runs.
func DecodePeerInputs(key string, tools json.RawMessage, failed []string) (PeerInputs, error) {
	var t toolAnswers
	if err := json.Unmarshal(tools, &t); err != nil {
		return PeerInputs{}, fmt.Errorf("view: the tools' answers: %w", err)
	}
	in := PeerInputs{Key: key, Failed: slices.Clone(failed)}
	in.Self, in.Unbound = selfOf(t)
	t.contactsInto(&in)
	in.Book = decodeBook(t, failed)
	if !slices.Contains(failed, "agents_status") {
		in.Agents = t.AgentsStatus
	}
	in.Clients = t.AgentClients
	t.inboxesInto(&in)
	t.roomsInto(&in)
	in.Keys = t.PersonKeys[key]
	in.Files = t.Files[key]
	return in, nil
}

// contactsInto sets the paired machines read, and the one shown among them.
func (t toolAnswers) contactsInto(in *PeerInputs) {
	if t.PairStatus == nil {
		return
	}
	in.Contacts = t.PairStatus.Contacts
	if i := slices.IndexFunc(in.Contacts, func(c protocol.PairingContactView) bool { return c.IdentityKey == in.Key }); i >= 0 {
		in.Contact = &in.Contacts[i]
	}
}

// inboxesInto sets the conversations read, and the shown machine's.
func (t toolAnswers) inboxesInto(in *PeerInputs) {
	if t.CheckInbox == nil {
		return
	}
	in.Inboxes = t.CheckInbox.Conversations
	if i := slices.IndexFunc(in.Inboxes, func(c Conversation) bool { return c.Contact == in.Key }); i >= 0 {
		in.Inbox = &in.Inboxes[i]
	}
}

// roomsInto sets the machine's hosted rooms read, with this Mac's rooms
// when both were read.
func (t toolAnswers) roomsInto(in *PeerInputs) {
	in.Rooms = t.Rooms["hosted:"+in.Key]
	if list := t.Rooms["list"]; in.Rooms != nil && list != nil {
		in.Rooms = joinRooms(list, in.Rooms)
	}
}

func decodeBook(t toolAnswers, failed []string) Book {
	b := Book{Members: t.PairbookMembers, Failed: slices.Contains(failed, "pairbook_spaces")}
	if t.PairbookSpaces != nil {
		b.Spaces = t.PairbookSpaces.Spaces
	}
	return b
}

// joinRooms keeps the room list and the machine's hosted rooms together:
// the rooms summary needs both read for this pairing.
func joinRooms(list, hosted json.RawMessage) json.RawMessage {
	out, _ := json.Marshal(map[string]json.RawMessage{"list": list, "hosted": hosted})
	return out
}

// failedRead: the tool's read failed this time.
func (in PeerInputs) failedRead(tool string) bool {
	return slices.Contains(in.Failed, tool)
}

// Client is one of this Mac's agent apps, as the window's agent_clients
// lists it: Agent is its own inbox's ID, "" when it reads this Mac's.
type Client struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Installed bool   `json:"installed"`
	Connected bool   `json:"connected"`
	Agent     string `json:"agent"`
	Other     bool   `json:"other"`
}

// selfOf is this Mac as the reads say: pair_status's identity, which the
// window takes, else whoami's. Reads that disagree, or none, are unbound.
func selfOf(t toolAnswers) (Self, bool) {
	var self Self
	if t.Whoami != nil {
		self = *t.Whoami
	}
	paired := ""
	if t.PairStatus != nil {
		paired = t.PairStatus.Identity
	}
	switch {
	case paired == "":
		return self, self.Identity == ""
	case self.Identity != "" && self.Identity != paired:
		self.Identity = paired
		return self, true
	}
	self.Identity = paired
	return self, false
}
