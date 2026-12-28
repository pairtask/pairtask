package messaging

import (
	"encoding/binary"
	"fmt"
	"strconv"
)

// People in rooms (#643), version 18. A room's host can add a paired
// workspace's person to a room, apart from its agents: adding an agent
// never adds its person, nor the reverse. A copy of a room post can be
// for that person as well as, or instead of, the workspace's agents; the
// person can post to the room and leave it. The person is the workspace's
// operator, named by no agent ID: each message says which part is the
// person's with explicit flags, never with the agent ID.
//
// Each time the host adds the person, it numbers the membership one
// higher (its generation), and never reuses a number for that pairing and
// room. A copy for the person carries the generation it was sent under; a
// post and a leave name the generation they belong to, and the host
// refuses either for any generation but the current one. So a delayed or
// replayed copy can't undo a leave, and a post never outlives the
// membership it was written under.

// RoomPersonVersion is the first version that carries people in rooms.
const RoomPersonVersion byte = 18

// RoomPerson is what of a room message is a person's.
type RoomPerson struct {
	// To: the copy is for the receiving workspace's person too, under Gen.
	To bool `json:"to,omitempty"`
	// Post: the sending workspace's person's own post to the receiver's
	// room, under Gen; From is empty and To names nobody.
	Post bool `json:"post,omitempty"`
	// Author: the relayed Author is a person, so its Agent is empty.
	Author bool `json:"author,omitempty"`
	// Tagged: the post asks the receiving workspace's person to look
	// (version 24): on a copy with To, or on a post to the receiver's own
	// room. It names nobody else and assigns nothing.
	Tagged bool `json:"tagged,omitempty"`
	// Gen is the membership generation, from 1, for To and Post; 0 for
	// an Author or a Tagged alone.
	Gen uint64 `json:"gen,omitempty"`
}

// Person flags as a frame carries them.
const (
	personTo     byte = 1 << 0
	personPost   byte = 1 << 1
	personAuthor byte = 1 << 2
	personTagged byte = 1 << 3
	personFlags       = personTo | personPost | personAuthor | personTagged
)

// personFieldBytes is the person field's size: the flags, then the
// generation as a big-endian uint64.
const personFieldBytes = 9

// personField is p as a frame carries it.
func personField(p RoomPerson) []byte {
	var flags byte
	for bit, set := range map[byte]bool{personTo: p.To, personPost: p.Post, personAuthor: p.Author, personTagged: p.Tagged} {
		if set {
			flags |= bit
		}
	}
	return binary.BigEndian.AppendUint64([]byte{flags}, p.Gen)
}

// decodePerson reads the person field: exactly its size, only known flags.
func decodePerson(b []byte) (*RoomPerson, error) {
	if len(b) != personFieldBytes || b[0]&^personFlags != 0 {
		return nil, fmt.Errorf("%w: room person", ErrProtocol)
	}
	f := b[0]
	return &RoomPerson{To: f&personTo != 0, Post: f&personPost != 0, Author: f&personAuthor != 0, Tagged: f&personTagged != 0, Gen: binary.BigEndian.Uint64(b[1:])}, nil
}

// personParts is what Hash covers of a message's person; none without one.
func personParts(p *RoomPerson) []string {
	if p == nil {
		return nil
	}
	parts := []string{"person", strconv.FormatBool(p.To), strconv.FormatBool(p.Post), strconv.FormatBool(p.Author), strconv.FormatUint(p.Gen, 10)}
	if p.Tagged { // only then, so every other message hashes as before
		parts = append(parts, "tagged")
	}
	return parts
}

// validPerson: m's person flags agree with the rest of it. A message
// without them must name no person author; one with them names at least
// one part, a generation exactly for a copy or a post, and a post is the
// sender's person's own: no agent sends it, it names no recipients, no
// author, and is for nobody's person.
func validPerson(m Message) bool {
	p := m.Person
	if p == nil {
		return !personAuthorNamed(m)
	}
	return m.Room != "" && p.consistent() && p.Author == personAuthorNamed(m) && (!p.Post || ownPost(m)) && (!p.Tagged || taggable(m))
}

// taggable: a tag goes on its sender's own post, never on one it relays,
// whose author's seal says nothing of it.
func taggable(m Message) bool { return m.Author == nil && len(m.Origin) == 0 }

// personAuthorNamed: m's author has no agent, so it can only be a person.
func personAuthorNamed(m Message) bool { return m.Author != nil && m.Author.Agent == "" }

// consistent: some part is a person's, and a generation is named exactly
// for a copy or a post.
func (p RoomPerson) consistent() bool {
	numbered := p.To || p.Post
	return (numbered || p.Author || p.Tagged) && numbered == (p.Gen != 0)
}

// ownPost: a person's post is its own alone: for nobody's person, with no
// author, sender, recipients or assignees.
func ownPost(m Message) bool {
	alone := !m.Person.To && !m.Person.Author
	return alone && m.From == "" && len(m.To)+len(m.Assigned) == 0
}

// PersonCopy: m is a copy of a room post for the receiving workspace's
// person.
func (m Message) PersonCopy() bool { return m.Person != nil && m.Person.To }

// PersonPost: m is the sending workspace's person's own post to the
// receiver's room.
func (m Message) PersonPost() bool { return m.Person != nil && m.Person.Post }

// PersonTagged: m asks the receiving workspace's person to look.
func (m Message) PersonTagged() bool { return m.Person != nil && m.Person.Tagged }

// RoomTagVersion is the first version whose room posts can tag the
// receiving workspace's person. The person field carries the tag, so the
// seal binds it with the room (RoomDigest).
const RoomTagVersion byte = 24

// RoomTagStore keeps a room post's tag for a person; a store that does
// speaks RoomTagVersion.
type RoomTagStore interface {
	KeepsRoomTags() bool
}

// keepsRoomTags: the store keeps tags for people.
func keepsRoomTags(st Store) bool {
	t, ok := st.(RoomTagStore)
	return ok && t.KeepsRoomTags()
}

// RoomPersonStore is a store that keeps people in rooms: copies for this
// side's person, its posts and leaves, and the hosts' memberships.
type RoomPersonStore interface {
	// KeepsRoomPeople is true for a store that does all of the above.
	KeepsRoomPeople() bool
}

// keepsRoomPeople: the store keeps leaves and people in rooms.
func keepsRoomPeople(st Store) bool {
	p, ok := st.(RoomPersonStore)
	return ok && p.KeepsRoomPeople() && keepsRoomLeaves(st)
}
