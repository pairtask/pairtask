package messaging_test

import (
	"errors"
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
)

var everyoneAt = time.Date(2026, 12, 16, 9, 13, 0, 0, time.UTC)

func everyoneMessage() m.Message {
	return m.Message{ID: "deadline", N: 3, CreatedAt: everyoneAt, Text: "can we talk", To: []string{"claude-1", "codex-1"}, Operator: true}
}

// A message to everyone round-trips as a routed frame with a ninth field,
// and a message without the flag keeps its eight-field frame.
func TestEveryoneRoutedRoundTrip(t *testing.T) {
	msg := everyoneMessage()
	wire := encodeRouted(t, msg)
	if got := decodeRouted(t, wire); !got.Operator || got.Hash() != msg.Hash() {
		t.Fatalf("decoded %+v", got)
	}
	plain := msg
	plain.Operator = false
	short := encodeRouted(t, plain)
	if len(wire) <= len(short) {
		t.Fatal("the flag didn't add a field")
	}
	if decodeRouted(t, short).Operator {
		t.Fatal("a plain frame decoded with the flag")
	}
}

func encodeRouted(t *testing.T, msg m.Message) []byte {
	t.Helper()
	wire, err := m.EncodeRouted(msg)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func decodeRouted(t *testing.T, wire []byte) m.Message {
	t.Helper()
	got, err := m.DecodeRouted(wire)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The flag is part of the message's identity only when set: a message
// without it hashes as before, and one with it differs.
func TestEveryoneHash(t *testing.T) {
	msg := everyoneMessage()
	plain := msg
	plain.Operator = false
	if msg.Hash() == plain.Hash() {
		t.Fatal("the flag doesn't change the hash")
	}
	legacy := m.Message{ID: plain.ID, N: plain.N, CreatedAt: plain.CreatedAt, Text: plain.Text, To: plain.To}
	if legacy.Hash() != plain.Hash() {
		t.Fatal("a message without the flag hashes differently")
	}
}

// The flag has one meaning: never without agents, on a review request or
// in a room.
func TestEveryoneRefusals(t *testing.T) {
	alone := everyoneMessage()
	alone.To = nil
	if _, err := m.EncodeRouted(alone); !errors.Is(err, m.ErrProtocol) {
		t.Fatalf("operator without agents encoded: %v", err)
	}
	if m.ValidRouting(alone) {
		t.Fatal("operator without agents valid")
	}
	review := everyoneMessage()
	review.To = review.To[:1]
	review.Review = &m.ReviewAsk{Base: "a", Head: "b"}
	if m.ValidRouting(review) {
		t.Fatal("a review request to everyone valid")
	}
	room := everyoneMessage()
	room.Room = "studio"
	if m.ValidRouting(room) {
		t.Fatal("a room message to everyone valid")
	}
	if !m.ValidRouting(everyoneMessage()) {
		t.Fatal("a message to everyone invalid")
	}
}

// A ninth field other than the single byte 1 is a protocol error.
func TestEveryoneOperatorFieldBytes(t *testing.T) {
	wire, err := m.EncodeRouted(everyoneMessage())
	if err != nil {
		t.Fatal(err)
	}
	if wire[len(wire)-1] != 1 {
		t.Fatalf("last byte %d", wire[len(wire)-1])
	}
	bad := append([]byte{}, wire...)
	bad[len(bad)-1] = 2
	if _, err := m.DecodeRouted(bad); !errors.Is(err, m.ErrProtocol) {
		t.Fatalf("operator field 2 decoded: %v", err)
	}
}
