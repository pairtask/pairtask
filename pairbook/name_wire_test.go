package pairbook

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"reflect"
	"testing"
)

func TestNameWireRoundTripsAndRefusesShortOrLongBytes(t *testing.T) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	id := KeyID(priv.Public().(ed25519.PublicKey))
	r := SignName(priv, NameRecord{Workspace: id, Name: "ChunFan's Mac", Seq: 3, At: 1_700_000_000_000})
	wire := r.Wire()
	got, err := ParseName(wire)
	if err != nil || !reflect.DeepEqual(got, r) {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	if got.Verify(id) != nil {
		t.Fatal("a parsed record no longer verifies")
	}
	for _, bad := range [][]byte{nil, wire[:len(wire)-1], append(append([]byte{}, wire...), 0), {0, 0, 0, 9, 1}} {
		if _, err := ParseName(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%d malformed bytes parsed: %v", len(bad), err)
		}
	}
}
