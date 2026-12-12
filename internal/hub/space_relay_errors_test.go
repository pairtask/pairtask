package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// relayListDirectory is a Pairbook whose relay list answers as told.
type relayListDirectory struct {
	partialGivenDirectory
	relays []space.RelayInfo
	err    error
}

func (d relayListDirectory) Relays(context.Context, space.Pin) ([]space.RelayInfo, error) {
	return d.relays, d.err
}
func (relayListDirectory) PublishRelayReach(context.Context, space.Pin, []string, time.Duration) error {
	return nil
}
func (relayListDirectory) MapRelayReach(context.Context, space.Pin, ed25519.PublicKey) (pairbook.SignedRelayReach, error) {
	return pairbook.SignedRelayReach{}, nil
}
func (relayListDirectory) Unpublish(context.Context, space.Pin) error { return nil }
func (relayListDirectory) RelayEnd(space.Pin, string) space.RelayEnd  { return space.RelayEnd{} }

// A relay list that can't be read says why, never that the Pairbook
// serves no relays; only an empty list says that.
func TestARelayListThatCantBeReadIsNotNoRelays(t *testing.T) {
	f := newPartialGivenFixture(t)
	dns := errors.New("lookup pairbook.example: no such host")
	for _, c := range []struct {
		dir     relayListDirectory
		want    error
		notWant error
	}{
		{dir: relayListDirectory{err: dns}, want: dns, notWant: errNoRelays},
		{dir: relayListDirectory{}, want: errNoRelays},
	} {
		dir := c.dir
		dir.partialGivenDirectory = partialGivenDirectory{f.f.d, f.directory}
		f.f.h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return dir, nil }})
		_, err := relaySlots{h: f.f.h, live: map[string]*relaySlot{}}.open(context.Background(), f.f.pin.Space, nil)
		if !saysOnly(err, c.want, c.notWant) {
			t.Errorf("relay list %v: open said %v", c.dir.err, err)
		}
	}
}

// saysOnly: err is want, and isn't notWant when one is given.
func saysOnly(err, want, notWant error) bool {
	if !errors.Is(err, want) {
		return false
	}
	return notWant == nil || !errors.Is(err, notWant)
}
