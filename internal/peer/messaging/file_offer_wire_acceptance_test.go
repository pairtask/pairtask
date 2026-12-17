package messaging

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Captured at 5db4c7e7. A reference with no grant must stay byte-compatible.
func TestFileOfferAcceptanceLegacyReference(t *testing.T) {
	m := fileRefsMessage(t, []fileRefSample{fileRefValid()})
	if got := fmt.Sprintf("%x", sha256.Sum256(fileRefsEncode(t, m))); got != "76294d5cc9464b9ac8b8736a1cecd73cb5ded5a0b6bc56cf0af5e301d710963b" {
		t.Fatalf("v12 reference encoding changed: %s", got)
	}
	if got := RefsDigest(m.Files); got != "49d9566d4dbb5deba1731b2f7f215fff334bb6d175474f8011a4e62d83d64b4b8b61e1b43b42a7bc3b06b320b113e32249ae40c79b45a45caba2d5d8909c3a2c" {
		t.Fatalf("legacy seal changed: %s", got)
	}
}

func offerWireMessage(t *testing.T) Message {
	m := fileRefsMessage(t, fileRefsCount(2))
	expires := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	m.Offers = []Offer{{ID: strings.Repeat("a", 32), Ref: 0, Expires: expires, Exec: true}, {ID: strings.Repeat("b", 32), Ref: 1, Expires: expires}}
	return m
}

func TestFileOfferAcceptanceNegotiation(t *testing.T) {
	m := offerWireMessage(t)
	plain := fileRefsEncode(t, m)
	sealed, err := EncodeSealed(plain, []byte("opaque"))
	if err != nil {
		t.Fatal(err)
	}
	for name, frame := range map[string][]byte{"plain": plain, "sealed": sealed} {
		t.Run(name, func(t *testing.T) {
			kind := fileRefsKind(t, frame)
			if _, err := (Session{Version: OfferVersion - 1}).decodeMessage(kind, frame); err == nil {
				t.Fatal("old session accepted offer")
			}
			got, err := (Session{Version: OfferVersion}).decodeMessage(kind, frame)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Files, m.Files) || !reflect.DeepEqual(got.Offers, m.Offers) {
				t.Fatalf("offer changed: %+v %+v", got.Files, got.Offers)
			}
			if _, err := (Session{Version: OfferVersion}).decodeMessage(kind, frame[:len(frame)-1]); err == nil {
				t.Fatal("truncated offer accepted")
			}
		})
	}
}

func TestFileOfferAcceptanceInvalidGrants(t *testing.T) {
	for name, change := range map[string]func(*Message){
		"missing-files":   func(m *Message) { m.Files = nil },
		"negative-index":  func(m *Message) { m.Offers[0].Ref = -1 },
		"past-end":        func(m *Message) { m.Offers[0].Ref = len(m.Files) },
		"duplicate-index": func(m *Message) { m.Offers[1].Ref = 0 },
		"duplicate-id":    func(m *Message) { m.Offers[1].ID = m.Offers[0].ID },
		"bad-id":          func(m *Message) { m.Offers[0].ID = strings.Repeat("z", 32) },
		"missing-expiry":  func(m *Message) { m.Offers[0].Expires = time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			m := offerWireMessage(t)
			change(&m)
			if _, err := encoderOf(m)(m); err == nil {
				t.Fatal("invalid grant encoded or silently stripped")
			}
		})
	}
}

func TestFileOfferAcceptanceChunkBounds(t *testing.T) {
	id := strings.Repeat("d", 32)
	c := Chunk{Offer: id, Offset: MaxFileBytes - ChunkBytes, Data: make([]byte, ChunkBytes), Final: true}
	wire, err := EncodeChunk(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) > 32<<10 {
		t.Fatalf("encoded chunk is %d bytes", len(wire))
	}
	got, err := DecodeChunk(wire)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("last chunk failed round trip: %v", err)
	}
	for _, offset := range []int64{-1, MaxFileBytes - ChunkBytes + 1, 1<<63 - 1} {
		c.Offset = offset
		if _, err := EncodeChunk(c); err == nil {
			t.Errorf("accepted offset %d", offset)
		}
	}
}
