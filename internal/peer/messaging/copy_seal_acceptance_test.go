package messaging_test

import (
	"bytes"
	"errors"
	"testing"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
)

func TestCopySealBothSignaturesRequired(t *testing.T) {
	inner, err := m.EncodeRoom(m.Message{ID: "copy", N: 1, CreatedAt: sessionAt, Room: "engineering", To: []string{"reader"}, Text: "signed post"})
	sessionOK(t, err)
	relay, origin := bytes.Repeat([]byte{1}, m.MaxSealBytes), []byte{2, 0, 3}
	wire, err := m.EncodeCopySealed(inner, relay, origin)
	sessionOK(t, err)
	kind, err := m.Kind(wire)
	sessionOK(t, err)
	if kind != 50 {
		t.Fatalf("copy frame kind %d", kind)
	}
	body, r, o, err := m.DecodeCopySealed(wire)
	sessionOK(t, err)
	if !bytes.Equal(body, inner) || !bytes.Equal(r, relay) || !bytes.Equal(o, origin) {
		t.Fatal("copy changed the message or one of its signatures")
	}
	for _, bad := range [][]byte{nil, make([]byte, m.MaxSealBytes+1)} {
		if _, err := m.EncodeCopySealed(inner, bad, origin); !errors.Is(err, m.ErrProtocol) {
			t.Errorf("relay length %d: %v", len(bad), err)
		}
		if _, err := m.EncodeCopySealed(inner, relay, bad); !errors.Is(err, m.ErrProtocol) {
			t.Errorf("origin length %d: %v", len(bad), err)
		}
	}
}
