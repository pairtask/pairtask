package messaging

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

var roomAt = time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)

func roomGuest() *RoomAuthor {
	return &RoomAuthor{Contact: "sha256:" + strings.Repeat("ab", 32), Label: "Siamion's laptop", Agent: "claude-2"}
}

func roomMessages() map[string]Message {
	plain := Message{ID: "room-plain", N: 3, CreatedAt: roomAt, Text: "to the room", Room: "design-review"}
	routed := Message{ID: "room-routed", N: 4, CreatedAt: roomAt, Text: "routed", From: "claude-1", To: []string{"codex-1"},
		ReplyTo: ReplyRef{ID: "parent", Author: ReplyByReceiver}, Room: "design-review"}
	files := routed
	files.ID, files.Files = "room-files", []FileRef{{Path: "designs/rooms.md", Size: 12, SHA256: strings.Repeat("c", 64)}}
	assigned := routed
	assigned.ID, assigned.To, assigned.Assigned = "room-assigned", []string{"claude-2", "codex-1"}, []string{"codex-1"}
	cases := map[string]Message{"plain": plain, "routed": routed, "routed-files": files, "routed-assigned": assigned}
	for name, m := range map[string]Message{"plain": plain, "routed": routed, "routed-files": files, "routed-assigned": assigned} {
		m.ID += "-relayed"
		m.Author = roomGuest()
		cases[name+"-author"] = m
	}
	return cases
}

func roomWire(t *testing.T, m Message) []byte {
	t.Helper()
	wire, err := encoderOf(m)(m)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func TestRoomWireAcceptanceRoundTripsEveryCarrierAtVersion15(t *testing.T) {
	inner := map[string]byte{"plain": FrameMessage, "routed": FrameRouted, "routed-files": FrameRefs, "routed-assigned": FrameRouted}
	for name, m := range roomMessages() {
		t.Run(name, func(t *testing.T) {
			wire := roomWire(t, m)
			roomWrapsCarrier(t, wire, inner[strings.TrimSuffix(name, "-author")])
			got, err := (Session{Version: RoomVersion}).decodeMessage(FrameRoom, wire)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, m) {
				t.Fatalf("round trip changed the message:\n got %+v\nwant %+v", got, m)
			}
			roomSurvivesSeal(t, wire, m)
		})
	}
}

// roomWrapsCarrier: the frame is a room frame around a carrier of kind.
func roomWrapsCarrier(t *testing.T, wire []byte, kind byte) {
	t.Helper()
	if got, _ := Kind(wire); got != FrameRoom {
		t.Fatalf("frame type %d, want FrameRoom", got)
	}
	f, err := decode(wire, roomShape)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := Kind(f[0]); got != kind {
		t.Fatalf("inner frame type %d", got)
	}
}

// roomSurvivesSeal: a sealed room frame decodes to the same room fields.
func roomSurvivesSeal(t *testing.T, wire []byte, m Message) {
	t.Helper()
	sealed, err := EncodeSealed(wire, []byte("opaque-seal"))
	if err != nil {
		t.Fatal(err)
	}
	unsealed, err := (Session{Version: RoomVersion}).decodeMessage(FrameSealed, sealed)
	if err != nil {
		t.Fatal(err)
	}
	if !sameRoomFieldsAs(unsealed, m) {
		t.Fatalf("sealed room message: %+v", unsealed)
	}
}

// sameRoomFieldsAs: both carry the same room, author and assignees.
func sameRoomFieldsAs(a, b Message) bool {
	return reflect.DeepEqual([]any{a.Room, a.Author, a.Assigned}, []any{b.Room, b.Author, b.Assigned})
}

func TestRoomWireAcceptanceDecodeTableRefusesRoomBelowVersion15(t *testing.T) {
	for name, m := range roomMessages() {
		t.Run(name, func(t *testing.T) {
			wire := roomWire(t, m)
			if _, err := (Session{Version: NameVersion}).decodeMessage(FrameRoom, wire); !errors.Is(err, ErrProtocol) {
				t.Fatalf("version 14 decoded a room frame: %v", err)
			}
			sealed, err := EncodeSealed(wire, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := (Session{Version: NameVersion}).decodeMessage(FrameSealed, sealed); !errors.Is(err, ErrProtocol) {
				t.Fatalf("version 14 decoded a sealed room frame: %v", err)
			}
		})
	}
}

func TestRoomWireAcceptanceSessionRefusesToSendRoomBelowVersion15(t *testing.T) {
	ctx := context.Background()
	for name, m := range roomMessages() {
		t.Run(name, func(t *testing.T) {
			// Frames and Store are nil: the refusal comes before either is used.
			if _, err := (Session{Version: NameVersion}).sendMessage(ctx, m); !errors.Is(err, ErrProtocol) {
				t.Fatalf("version 14 sent a room message: %v", err)
			}
			if err := (Session{Version: RoomVersion}).carriesRoom(ctx, m); err != nil {
				t.Fatalf("version 15 refused a room message: %v", err)
			}
		})
	}
	authorOnly := Message{ID: "author-only", Author: roomGuest()}
	if err := (Session{Version: NameVersion}).carriesRoom(ctx, authorOnly); !errors.Is(err, ErrProtocol) {
		t.Fatalf("version 14 let an author through: %v", err)
	}
}

func TestRoomWireAcceptanceNoRoomKeepsLegacyBytesAndHash(t *testing.T) {
	m := Message{ID: "legacy", N: 7, CreatedAt: time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC), Text: "unchanged wire identity"}
	wire := roomWire(t, m)
	want := "010200066c6567616379000800000000000000070014323032362d31302d32385431323a30303a30305a0017756e6368616e6765642077697265206964656e74697479"
	if hex.EncodeToString(wire) != want {
		t.Fatal("no-room legacy frame changed")
	}
	hash := m.Hash()
	if hex.EncodeToString(hash[:]) != "bbb373ddd28b94f51a02faaa6177e4f38af05822dbe22981426372d9bac8e074" {
		t.Fatal("no-room legacy hash changed")
	}
	for name, m := range roomMessages() {
		bare := m
		bare.Room, bare.Author, bare.Assigned = "", nil, nil
		inner, err := encoderOf(bare)(bare)
		if err != nil {
			t.Fatal(err)
		}
		if f, _ := decode(roomWire(t, m), roomShape); !reflect.DeepEqual(f[0], inner) {
			t.Fatalf("%s: the wrapped frame differs from the frame without a room", name)
		}
	}
}

func TestRoomWireAcceptanceRoomAndAuthorBindHash(t *testing.T) {
	base := roomMessages()["routed-author"]
	original := base.Hash()
	variants := map[string]func(*Message){
		"no room or author": func(m *Message) { m.Room, m.Author = "", nil },
		"no author":         func(m *Message) { m.Author = nil },
		"room":              func(m *Message) { m.Room = "other-room" },
		"contact":           func(m *Message) { m.Author.Contact = "sha256:" + strings.Repeat("cd", 32) },
		"label":             func(m *Message) { m.Author.Label = "elsewhere" },
		"empty label":       func(m *Message) { m.Author.Label = "" },
		"agent":             func(m *Message) { m.Author.Agent = "codex-2" },
		"assigned":          func(m *Message) { m.Assigned = []string{"codex-1"} },
	}
	for name, change := range variants {
		t.Run(name, func(t *testing.T) {
			m := base
			author := *base.Author
			m.Author = &author
			change(&m)
			if m.Hash() == original {
				t.Fatal("room change not covered by the message's identity")
			}
		})
	}
	if base.Hash() != original {
		t.Fatal("hash not stable")
	}
}

func roomInvalidCases() map[string]Message {
	ok := roomMessages()["routed-author"]
	cases := map[string]Message{}
	for name, room := range map[string]string{"upper": "Design", "underscore": "a_b", "space": "a b", "long": strings.Repeat("a", 65), "unicode": "zimmer-ü"} {
		m := ok
		m.Room = room
		cases["room "+name] = m
	}
	authorOnly := ok
	authorOnly.Room = ""
	cases["author without room"] = authorOnly
	for name, assigned := range map[string][]string{"outside to": {"claude-9"}, "unsorted": {"codex-1", "claude-1"}, "repeated": {"codex-1", "codex-1"}} {
		m := ok
		m.To, m.Assigned = []string{"claude-1", "codex-1"}, assigned
		cases["assigned "+name] = m
	}
	assignedOnly := ok
	assignedOnly.Room, assignedOnly.Author, assignedOnly.Assigned = "", nil, []string{"codex-1"}
	cases["assigned without room"] = assignedOnly
	review := Message{ID: "review", N: 1, CreatedAt: roomAt, Text: "review", To: []string{"codex-1"}, Room: "design-review",
		Review: &ReviewAsk{Forge: "github", Repository: "pairtask/pairtask", Change: "622", Scope: "full"}}
	cases["review request"] = review
	authors := map[string]func(*RoomAuthor){
		"contact scheme":  func(a *RoomAuthor) { a.Contact = strings.Repeat("ab", 32) },
		"contact upper":   func(a *RoomAuthor) { a.Contact = "sha256:" + strings.Repeat("AB", 32) },
		"contact short":   func(a *RoomAuthor) { a.Contact = "sha256:abc" },
		"contact empty":   func(a *RoomAuthor) { a.Contact = "" },
		"label long":      func(a *RoomAuthor) { a.Label = strings.Repeat("é", 33) },
		"label control":   func(a *RoomAuthor) { a.Label = "bad\nlabel" },
		"label utf8":      func(a *RoomAuthor) { a.Label = "\xff" },
		"agent empty":     func(a *RoomAuthor) { a.Agent = "" },
		"agent operator":  func(a *RoomAuthor) { a.Agent = "operator" },
		"agent broadcast": func(a *RoomAuthor) { a.Agent = "*" },
		"agent long":      func(a *RoomAuthor) { a.Agent = strings.Repeat("a", AgentIDBytes+1) },
	}
	for name, change := range authors {
		a := roomGuest()
		change(a)
		m := ok
		m.Author = a
		cases[name] = m
	}
	return cases
}

func TestRoomWireAcceptanceRejectsInvalidRoomFields(t *testing.T) {
	for name, m := range roomInvalidCases() {
		t.Run(name, func(t *testing.T) {
			if _, err := encoderOf(m)(m); !errors.Is(err, ErrProtocol) {
				t.Fatalf("encoded: %v", err)
			}
		})
	}
}

// roomFrame builds a room frame by hand, bypassing EncodeRoom's checks.
func roomFrame(t *testing.T, inner []byte, room string, author []byte) []byte {
	t.Helper()
	frame, err := encode(FrameRoom, inner, []byte(room), author, nil)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func TestRoomWireAcceptanceDecodeRejectsOutOfBoundsFrames(t *testing.T) {
	plain := Message{ID: "p", N: 1, CreatedAt: roomAt, Text: "t"}
	inner := roomWire(t, plain)
	review := Message{ID: "r", N: 1, CreatedAt: roomAt, Text: "t", To: []string{"codex-1"},
		Review: &ReviewAsk{Forge: "github", Repository: "pairtask/pairtask", Change: "622", Scope: "full"}}
	reviewWire := roomWire(t, review)
	good := authorField(roomGuest())
	bad := *roomGuest()
	bad.Agent = "operator"
	nested := roomWire(t, roomMessages()["plain"])
	frames := map[string][]byte{
		"empty room":       roomFrame(t, inner, "", nil),
		"invalid room":     roomFrame(t, inner, "Bad Room", nil),
		"review carrier":   roomFrame(t, reviewWire, "design-review", nil),
		"nested room":      roomFrame(t, nested, "design-review", nil),
		"author trailing":  roomFrame(t, inner, "design-review", append(append([]byte(nil), good...), 0)),
		"author truncated": roomFrame(t, inner, "design-review", good[:len(good)-1]),
		"author invalid":   roomFrame(t, inner, "design-review", authorField(&bad)),
		"missing field":    func() []byte { f, _ := encode(FrameRoom, inner, []byte("design-review"), good); return f }(),
		"assigned outside": func() []byte {
			f, _ := encode(FrameRoom, inner, []byte("design-review"), nil, assignedField([]string{"codex-1"}))
			return f
		}(),
		"assigned cut": func() []byte {
			f, _ := encode(FrameRoom, inner, []byte("design-review"), nil, []byte{0, 5, 'a'})
			return f
		}(),
	}
	for name, frame := range frames {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeRoom(frame); !errors.Is(err, ErrProtocol) {
				t.Fatalf("decoded: %v", err)
			}
		})
	}
	if m, err := DecodeRoom(roomFrame(t, inner, "design-review", good)); err != nil || !reflect.DeepEqual(m.Author, roomGuest()) {
		t.Fatalf("a hand-built valid frame: %+v, %v", m, err)
	}
}
