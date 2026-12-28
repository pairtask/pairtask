package messaging

import (
	"context"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rooms (#622), version 15: a message may name the sender's local room it
// belongs to and, when the room's owner relays a guest's post to the
// room's other members, the guest who wrote it. The frame wraps the one
// the message would otherwise go as, and only a message with a room ever
// uses it, so every other message travels and hashes as before at every
// version.

const (
	// RoomVersion is the first version that carries rooms.
	RoomVersion byte = 15
	// FrameRoom is a plain, routed or file-referencing message frame, its
	// room and the author it relays, if any.
	FrameRoom byte = 39
	// RoomAuthorLabelBytes bounds an author's label.
	RoomAuthorLabelBytes = 64
)

const roomContactScheme = "sha256:"

// roomID is a room's name as internal/protocol admits one
// (protocol.ValidateRoomID); copied, as that package imports this one.
var roomID = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// RoomAuthor is the guest whose room post the room's owner relays: the
// guest workspace's identity key, the name it goes by there and the agent
// that wrote the post.
type RoomAuthor struct {
	Contact string `json:"contact"`
	Label   string `json:"label,omitempty"`
	Agent   string `json:"agent"`
}

// Valid reports an author a message may carry: a "sha256:" identity key,
// a label of at most RoomAuthorLabelBytes UTF-8 without control
// characters (empty allowed), and an agent ID.
func (a RoomAuthor) Valid() bool {
	return validRoomContact(a.Contact) && validAuthorLabel(a.Label) && ValidAgent(a.Agent)
}

// ValidRoom reports a room a message may name: 1 to 64 of a-z, 0-9 and -.
func ValidRoom(room string) bool { return roomID.MatchString(room) && room != reservedSquare }

// reservedSquare is the public conversation's name, never a room
// (protocol.RoomSquare).
const reservedSquare = "square"

// validRoomContact: "sha256:" and 64 lower-case hex digits, the identity
// key form every contact has.
func validRoomContact(key string) bool {
	digest, ok := strings.CutPrefix(key, roomContactScheme)
	return ok && validDigest(digest)
}

// validAuthorLabel: up to RoomAuthorLabelBytes of UTF-8 without control
// characters.
func validAuthorLabel(label string) bool {
	if len(label) > RoomAuthorLabelBytes {
		return false
	}
	return utf8.ValidString(label) && !strings.ContainsFunc(label, unicode.IsControl)
}

// roomCarriable: m's room is valid, and so are its author, assignees and
// person flags, if any. A person author has no agent (version 18).
func roomCarriable(m Message) bool {
	return ValidRoom(m.Room) && validAuthor(m) && validAssigned(m) && validPerson(m)
}

// validAuthor: no author, an agent author, or, flagged as one, a person.
func validAuthor(m Message) bool {
	a := m.Author
	switch {
	case a == nil:
		return true
	case m.Person != nil && m.Person.Author:
		return a.Agent == "" && validRoomContact(a.Contact) && validAuthorLabel(a.Label)
	}
	return a.Valid()
}

// MaxRoomAssigned bounds a room post's assignees, as the operator's
// mentions are bounded.
const MaxRoomAssigned = 16

// validAssigned: at most MaxRoomAssigned of m's recipients, sorted
// without repeats.
func validAssigned(m Message) bool {
	if len(m.Assigned) > MaxRoomAssigned || !sortedUnique(m.Assigned) {
		return false
	}
	for _, a := range m.Assigned {
		if !slices.Contains(m.To, a) {
			return false
		}
	}
	return true
}

// sortedUnique: in order, with no repeats.
func sortedUnique(list []string) bool {
	for i := 1; i < len(list); i++ {
		if list[i-1] >= list[i] {
			return false
		}
	}
	return true
}

// assignedParts is what Hash covers of a room post's assignees; none for
// a message without any.
func assignedParts(assigned []string) []string {
	if len(assigned) == 0 {
		return nil
	}
	return append([]string{"assigned", strconv.Itoa(len(assigned))}, assigned...)
}

// hasRoom: a message with room fields, valid or not.
func hasRoom(m Message) bool {
	return m.Room != "" || m.Author != nil || len(m.Assigned) > 0 || m.Person != nil
}

// roomParts is what Hash covers of a message's room and author, in order;
// none for a message without either, which hashes as it always did.
func roomParts(m Message) []string {
	var parts []string
	if m.Room != "" {
		parts = append(parts, "room", m.Room)
	}
	if a := m.Author; a != nil {
		parts = append(parts, "author", a.Contact, a.Label, a.Agent)
	}
	return parts
}

// A room frame has four fields, five with a person (version 18).
var (
	roomShape       = shape{FrameRoom, 4}
	roomPersonShape = shape{FrameRoom, 5}
)

// roomCarriers are the frames a room may wrap, each with its decoder: a
// message to the operator or to agents, with or without file references,
// never a review request.
var roomCarriers = map[byte]func([]byte) (Message, error){
	FrameMessage: DecodeMessage, FrameRouted: DecodeRouted, FrameRefs: DecodeRefs, FrameOffers: DecodeOffers,
}

// EncodeRoom is a message with a room: the frame it would go as without
// its room, author and assignees, the room, the author as its contact,
// label and agent, each with its length (an empty field for none), then
// the assignees, each with its length (an empty field for none).
// From version 18, a fifth field carries the person flags, when set.
func EncodeRoom(m Message) ([]byte, error) {
	if m.Review != nil || !roomCarriable(m) {
		return nil, fmt.Errorf("%w: room", ErrProtocol)
	}
	bare := m
	bare.Room, bare.Author, bare.Assigned, bare.Person = "", nil, nil, nil
	inner, err := encoderOf(bare)(bare)
	if err != nil {
		return nil, err
	}
	fields := [][]byte{inner, []byte(m.Room), authorField(m.Author), assignedField(m.Assigned)}
	if m.Person != nil {
		fields = append(fields, personField(*m.Person))
	}
	return encode(FrameRoom, fields...)
}

// assignedField is a room post's assignees as a frame carries them, each
// with a big-endian uint16 length.
func assignedField(assigned []string) []byte {
	var field []byte
	for _, a := range assigned {
		field = binary.BigEndian.AppendUint16(field, uint16(len(a)))
		field = append(field, a...)
	}
	return field
}

// decodeAssigned reads the assignees field: fields back to back to its end.
func decodeAssigned(b []byte) ([]string, error) {
	var assigned []string
	for rest := b; len(rest) > 0; {
		field, more, err := nextField(rest)
		if err != nil {
			return nil, err
		}
		assigned, rest = append(assigned, string(field)), more
	}
	return assigned, nil
}

// authorField is an author as a frame carries it: nothing for none, else
// its three fields, each with a big-endian uint16 length.
func authorField(a *RoomAuthor) []byte {
	if a == nil {
		return nil
	}
	var field []byte
	for _, part := range []string{a.Contact, a.Label, a.Agent} {
		field = binary.BigEndian.AppendUint16(field, uint16(len(part)))
		field = append(field, part...)
	}
	return field
}

// DecodeRoom reads a message with a room; a frame outside the bounds is a
// protocol error.
func DecodeRoom(frame []byte) (Message, error) {
	f, err := decodeRoomFields(frame)
	if err != nil {
		return Message{}, err
	}
	m, err := roomInner(f[0])
	if err != nil {
		return Message{}, err
	}
	if len(f) == roomPersonShape.fields {
		if m.Person, err = decodePerson(f[4]); err != nil {
			return Message{}, err
		}
	}
	if m.Author, err = decodeAuthor(f[2]); err != nil {
		return Message{}, err
	}
	if m.Assigned, err = decodeAssigned(f[3]); err != nil {
		return Message{}, err
	}
	if m.Room = string(f[1]); !roomCarriable(m) {
		return Message{}, fmt.Errorf("%w: room", ErrProtocol)
	}
	return m, nil
}

// decodeRoomFields splits a room frame of either shape.
func decodeRoomFields(frame []byte) ([][]byte, error) {
	if f, err := decode(frame, roomPersonShape); err == nil {
		return f, nil
	}
	return decode(frame, roomShape)
}

// roomInner reads the frame a room wraps, one of roomCarriers.
func roomInner(frame []byte) (Message, error) {
	kind, err := Kind(frame)
	if err != nil {
		return Message{}, err
	}
	carrier, ok := roomCarriers[kind]
	if !ok {
		return Message{}, fmt.Errorf("%w: room on frame type %d", ErrProtocol, kind)
	}
	return carrier(frame)
}

// decodeAuthor reads the author field: empty for none, else exactly three
// fields and nothing after. Whether its agent may be empty, for a person,
// is roomCarriable's to say.
func decodeAuthor(b []byte) (*RoomAuthor, error) {
	if len(b) == 0 {
		return nil, nil
	}
	fields := make([]string, 0, 3)
	rest := b
	for range 3 {
		field, more, err := nextField(rest)
		if err != nil {
			return nil, err
		}
		fields, rest = append(fields, string(field)), more
	}
	if len(rest) != 0 {
		return nil, fmt.Errorf("%w: room author trailing bytes", ErrProtocol)
	}
	return &RoomAuthor{Contact: fields[0], Label: fields[1], Agent: fields[2]}, nil
}

// RoomStore is a store that keeps a message's room and author: Queue and
// Accept keep them, Page and Offer return them, and Offer never offers a
// message with a room to a session whose version carries none. A name
// store that is one speaks RoomVersion.
type RoomStore interface {
	// KeepsRooms is true for a store that does all of the above.
	KeepsRooms() bool
}

// keepsRooms: the store keeps rooms.
func keepsRooms(st Store) bool {
	r, ok := st.(RoomStore)
	return ok && r.KeepsRooms()
}

// carriesRoom refuses to send m when it has a room, author or operator
// flag this session's version doesn't carry. The store never offers one
// there; this is the last check that none travels without them.
func (s Session) carriesRoom(_ context.Context, m Message) error {
	if s.Version < fieldsVersionOf(m) {
		return fmt.Errorf("%w: room or operator at version %d", ErrProtocol, s.Version)
	}
	return nil
}

// roomVersionOf is the first version that carries m's room fields: 0 for
// a message without any.
func roomVersionOf(m Message) byte {
	switch {
	case m.PersonTagged():
		return RoomTagVersion
	case m.Person != nil:
		return RoomPersonVersion
	case hasRoom(m):
		return RoomVersion
	}
	return 0
}

// roomDomain separates what RoomDigest hashes from any other use of
// SHA-512: the name, then a zero byte.
const roomDomain = "pairtask-room-v1\x00"

// RoomDigest names a message's room and author: the SHA-512 of roomDomain,
// the room with its length and the author field as a frame carries them,
// in hex; "" for a message without a room, or one no frame carries. A
// seal binds it (#622), as RefsDigest binds files.
func RoomDigest(m Message) string {
	if m.Room == "" || !roomCarriable(m) {
		return ""
	}
	b := []byte(roomDomain)
	b = binary.BigEndian.AppendUint16(b, uint16(len(m.Room)))
	b = append(b, m.Room...)
	a := authorField(m.Author)
	b = binary.BigEndian.AppendUint16(b, uint16(len(a)))
	b = append(b, a...)
	b = append(b, assignedField(m.Assigned)...)
	if m.Person != nil { // version 18: a seal binds the person too
		b = append(append(b, "person"...), personField(*m.Person)...)
	}
	sum := sha512.Sum512(b)
	return hex.EncodeToString(sum[:])
}
