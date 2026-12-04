package invitedoor

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
	"time"
)

func testKey(t *testing.T) ([]byte, [BootIDSize]byte) {
	t.Helper()
	key := make([]byte, KeySize)
	var boot [BootIDSize]byte
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(boot[:]); err != nil {
		t.Fatal(err)
	}
	return key, boot
}

func encode(t *testing.T, key []byte, boot [BootIDSize]byte, r Request) []byte {
	t.Helper()
	frame, err := Encode(key, boot, r)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

// A frame the app made under the door key reads back as it was sent.
func TestFrameRoundTrip(t *testing.T) {
	key, boot := testKey(t)
	in := Request{Action: Create, Nonce: [NonceSize]byte{7}, Body: []byte(`{"label":"Anna"}`)}
	got, err := Read(bytes.NewReader(encode(t, key, boot, in)), key, boot)
	if err != nil {
		t.Fatal(err)
	}
	if got.Action != in.Action || got.Nonce != in.Nonce || !bytes.Equal(got.Body, in.Body) {
		t.Fatalf("got %+v, want %+v", got, in)
	}
}

// Every byte counts: a frame changed anywhere, made under another key or
// for another owner instance, is refused.
func TestFrameRefusesAnythingNotSignedForThisOwner(t *testing.T) {
	key, boot := testKey(t)
	frame := encode(t, key, boot, Request{Action: Withdraw, Body: []byte("x")})
	for i := range frame {
		bad := bytes.Clone(frame)
		bad[i] ^= 0x01
		if _, err := Read(bytes.NewReader(bad), key, boot); err == nil {
			t.Fatalf("byte %d flipped: accepted", i)
		}
	}
	other, otherBoot := testKey(t)
	if _, err := Read(bytes.NewReader(frame), other, boot); !errors.Is(err, ErrMAC) {
		t.Fatalf("another key: %v", err)
	}
	if _, err := Read(bytes.NewReader(frame), key, otherBoot); !errors.Is(err, ErrMAC) {
		t.Fatalf("another owner instance: %v", err)
	}
}

// The header is checked before any body is read: an unknown version or
// action, or a body over MaxBody, is refused without reading it.
func TestFrameBoundsTheHeader(t *testing.T) {
	key, boot := testKey(t)
	good := encode(t, key, boot, Request{Action: Links})
	cases := map[string]struct {
		patch func([]byte)
		want  error
	}{
		"version":  {func(f []byte) { f[0] = 2 }, ErrVersion},
		"action 0": {func(f []byte) { f[1] = 0 }, ErrAction},
		"action 7": {func(f []byte) { f[1] = 7 }, ErrAction},
		"too long": {func(f []byte) { copy(f[2+NonceSize:], []byte{0, 1, 0, 1}) }, ErrSize},
	}
	for name, c := range cases {
		bad := bytes.Clone(good)
		c.patch(bad)
		if _, err := Read(bytes.NewReader(bad[:headerSize]), key, boot); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if _, err := Encode(key, boot, Request{Action: 9}); !errors.Is(err, ErrAction) {
		t.Errorf("encode action 9: %v", err)
	}
	if _, err := Encode(key, boot, Request{Action: Create, Body: make([]byte, MaxBody+1)}); !errors.Is(err, ErrSize) {
		t.Errorf("encode oversized: %v", err)
	}
}

// A nonce is good once, within NonceTTL, and only where it was issued.
func TestNoncesAreSingleUseAndExpire(t *testing.T) {
	now := time.Unix(1_000, 0)
	n := NewNonces(func() time.Time { return now })
	a, err := n.Issue()
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Spend(a); err != nil {
		t.Fatalf("first use: %v", err)
	}
	if err := n.Spend(a); !errors.Is(err, ErrNonce) {
		t.Fatalf("replay: %v", err)
	}
	b, _ := n.Issue()
	now = now.Add(NonceTTL)
	if err := n.Spend(b); !errors.Is(err, ErrNonce) {
		t.Fatalf("expired: %v", err)
	}
	if err := NewNonces(nil).Spend([NonceSize]byte{1}); !errors.Is(err, ErrNonce) {
		t.Fatalf("never issued: %v", err)
	}
}

// Connections that never send can't grow the outstanding set past its
// bound; expired ones make room again.
func TestNoncesAreBounded(t *testing.T) {
	now := time.Unix(1_000, 0)
	n := NewNonces(func() time.Time { return now })
	for range maxOutstanding {
		if _, err := n.Issue(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := n.Issue(); !errors.Is(err, ErrBusy) {
		t.Fatalf("over the bound: %v", err)
	}
	now = now.Add(NonceTTL)
	if _, err := n.Issue(); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
}
