package messaging_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// Presence (#497): a node's kind and the apps reading its inbox, version 13.

func TestPresenceCodecRoundTrips(t *testing.T) {
	for _, p := range []messaging.Presence{
		{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop", "Codex"}},
		{Kind: messaging.KindBroker, Readers: []string{}},
		{Kind: messaging.KindUnknown, Readers: []string{}},
	} {
		frame, err := messaging.EncodePresence(p)
		if err != nil {
			t.Fatal(err)
		}
		got, err := messaging.DecodePresence(frame)
		if err != nil {
			t.Fatal(err)
		}
		if !samePresence(got, p) {
			t.Fatalf("round trip of %+v: %+v", p, got)
		}
	}
}

func TestPresenceCodecRefusesWhatItCannotCarry(t *testing.T) {
	tooMany := make([]string, messaging.MaxAgents+1)
	for i := range tooMany {
		tooMany[i] = "r"
	}
	for name, p := range map[string]messaging.Presence{
		"kind":        {Kind: 9},
		"empty name":  {Readers: []string{""}},
		"too many":    {Readers: tooMany},
		"name length": {Readers: []string{strings.Repeat("x", 1<<16)}},
	} {
		if _, err := messaging.EncodePresence(p); !errors.Is(err, messaging.ErrProtocol) {
			t.Fatalf("%s: encoded, err %v", name, err)
		}
	}
}

// A kind from a newer peer reads as unknown, never as an error.
func TestPresenceFromANewerKindReadsAsUnknown(t *testing.T) {
	frame, err := messaging.EncodePresence(messaging.Presence{Kind: messaging.KindBroker, Readers: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	frame[4] = 7 // the kind byte: frame version, type, uint16 length, kind
	got, err := messaging.DecodePresence(frame)
	if err != nil {
		t.Fatalf("newer kind: %v", err)
	}
	if !samePresence(got, messaging.Presence{Kind: messaging.KindUnknown, Readers: []string{"a"}}) {
		t.Fatalf("newer kind: %+v", got)
	}
	if _, err := messaging.DecodePresence(append(frame[:len(frame):len(frame)], 0)); !errors.Is(err, messaging.ErrProtocol) {
		t.Fatalf("trailing byte accepted: %v", err)
	}
}

// pipe is two Frames joined: what one side sends the other receives.
type pipe struct {
	in, out chan []byte
	done    <-chan struct{}
}

func pipes(done <-chan struct{}) (messaging.Frames, messaging.Frames) {
	a, b := make(chan []byte, 64), make(chan []byte, 64)
	return pipe{in: a, out: b, done: done}, pipe{in: b, out: a, done: done}
}

func (p pipe) Send(b []byte) error {
	select {
	case p.out <- append([]byte{}, b...):
		return nil
	case <-p.done:
		return io.EOF
	}
}

func (p pipe) Recv() ([]byte, error) {
	select {
	case b := <-p.in:
		return b, nil
	case <-p.done:
		return nil, io.EOF
	}
}

const presencePeer = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

type presenceSide struct {
	db    *store.Store
	store messaging.Store
	about string // the contact this side's store knows the other as
}

func newPresenceSide(t *testing.T, about string, identity bool, own messaging.Presence) presenceSide {
	t.Helper()
	db, _ := sessionFixtureFor(t, about)
	db.SetOwnPresence(func() messaging.Presence { return own })
	bound, err := db.PeerMessages().Admit(context.Background(), about)
	sessionOK(t, err)
	var st messaging.Store = bound
	if identity {
		st = identityEnabled{bound}
	}
	return presenceSide{db, st, about}
}

// exchange runs one round between a dialer and a server and answers the
// version they agreed.
func exchange(t *testing.T, dialer, server presenceSide) byte {
	t.Helper()
	v, _ := exchangeResult(t, dialer, server)
	return v
}

// exchangeResult is exchange, with the server's result.
func exchangeResult(t *testing.T, dialer, server presenceSide) (byte, messaging.Result) {
	t.Helper()
	done := make(chan struct{})
	defer close(done)
	a, b := pipes(done)
	ctx := context.Background()
	type outcome struct {
		result  messaging.Result
		version byte
		err     error
	}
	served := make(chan outcome, 1)
	go func() {
		r, v, err := messaging.Session{Frames: b, Store: server.store, Contact: server.about, Now: func() time.Time { return sessionAt }}.OpenServe(ctx)
		served <- outcome{r, v, err}
	}()
	_, version, err := messaging.Session{Frames: a, Store: dialer.store, Contact: dialer.about, Now: func() time.Time { return sessionAt }}.OpenDial(ctx)
	got := <-served
	if err != nil {
		t.Fatalf("round: dialer %v", err)
	}
	if got.err != nil {
		t.Fatalf("round: server %v", got.err)
	}
	if got.version != version {
		t.Fatalf("round: dialer agreed %d, server %d", version, got.version)
	}
	return version, got.result
}

func expectPresence(t *testing.T, side presenceSide, want messaging.Presence) {
	t.Helper()
	got, err := side.db.PeerMessages().PeerPresence(context.Background(), side.about)
	if err != nil {
		t.Fatalf("presence of %s: %v", side.about, err)
	}
	if !samePresence(got.Presence, want) {
		t.Fatalf("presence of %s: %+v; want %+v", side.about, got.Presence, want)
	}
	if got.At.IsZero() {
		t.Fatalf("presence of %s has no time", side.about)
	}
}

// Two default stores (14 ↔ 14, names since #557), and an identity store
// with a default one (15 ↔ 14), each way round: both agree 14 or 15 and
// each keeps what the other said it is.
func TestPresenceCrossesARoundEitherWay(t *testing.T) {
	desk := messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop"}}
	box := messaging.Presence{Kind: messaging.KindBroker, Readers: []string{}}
	for _, c := range []struct {
		name               string
		dialerID, serverID bool
		want               byte
	}{
		{"14-14", false, false, messaging.NameVersion},
		{"15-14", true, false, messaging.NameVersion},
		{"14-15", false, true, messaging.NameVersion},
		{"15-15", true, true, messaging.IdentityVersion},
	} {
		t.Run(c.name, func(t *testing.T) {
			dialer := newPresenceSide(t, sessionContact, c.dialerID, desk)
			server := newPresenceSide(t, presencePeer, c.serverID, box)
			if v := exchange(t, dialer, server); v != c.want {
				t.Fatalf("agreed %d, want %d", v, c.want)
			}
			expectPresence(t, server, desk)
			expectPresence(t, dialer, box)
		})
	}
}

// A peer that speaks 12 agrees 12 and is never sent presence.
func TestPresenceIsNeverSentBelowItsVersion(t *testing.T) {
	db, _ := sessionFixture(t)
	db.SetOwnPresence(func() messaging.Presence {
		return messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop"}}
	})
	bound, err := db.PeerMessages().Admit(context.Background(), sessionContact)
	sessionOK(t, err)
	frames := &scriptFrames{input: [][]byte{epochSessionHello(t, messaging.RefsVersion), epochSessionID(t, bound.PairingID())}}
	_, version, _ := sessionSide(frames, bound).OpenServe(context.Background())
	if version != messaging.RefsVersion {
		t.Fatalf("agreed %d with a v12 peer", version)
	}
	for _, f := range frames.sent {
		if kind, _ := messaging.Kind(f); kind == messaging.FramePresence {
			t.Fatal("presence sent to a v12 peer")
		}
	}
}

// A reader connecting is progress on its own, so the operator's page
// refreshes; the same presence again is not (case by codex-1).
func TestAPresenceChangeAloneMovesTheRound(t *testing.T) {
	own := messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{}}
	dialer := newPresenceSide(t, sessionContact, false, messaging.Presence{})
	dialer.db.SetOwnPresence(func() messaging.Presence { return own })
	server := newPresenceSide(t, presencePeer, false, messaging.Presence{Kind: messaging.KindBroker})
	exchangeResult(t, dialer, server)

	own = messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop"}}
	if _, r := exchangeResult(t, dialer, server); !r.PresenceChanged || !r.Moved() {
		t.Fatalf("a reader connecting: %+v", r)
	}
	if _, r := exchangeResult(t, dialer, server); r.PresenceChanged {
		t.Fatalf("the same presence again counted as a change: %+v", r)
	}
}

// v12PeerStore is the same real store with every version-12 capability and
// no presence, as a released peer before #497 is.
type v12PeerStore interface {
	v9PeerStore
	messaging.SealStore
	messaging.ClaimStore
	messaging.RefsStore
}

type legacyRefsPeer struct{ v12PeerStore }

// A full round with a version-12 peer, either side dialing, agrees 12 and
// neither side keeps any presence (case by codex-1).
func TestPresenceIsNeverExchangedWithAVersion12Peer(t *testing.T) {
	desk := messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop"}}
	for _, newDials := range []bool{true, false} {
		current := newPresenceSide(t, sessionContact, false, desk)
		old := newPresenceSide(t, presencePeer, false, desk)
		old.store = legacyRefsPeer{old.store.(v12PeerStore)}
		dialer, server := current, old
		if !newDials {
			dialer, server = old, current
		}
		if v := exchange(t, dialer, server); v != messaging.RefsVersion {
			t.Fatalf("new side dials %v: agreed %d, want 12", newDials, v)
		}
		for _, side := range []presenceSide{current, old} {
			got, err := side.db.PeerMessages().PeerPresence(context.Background(), side.about)
			if err != nil {
				t.Fatal(err)
			}
			if !got.At.IsZero() {
				t.Fatalf("new side dials %v: %s kept presence %+v, %v", newDials, side.about, got, err)
			}
		}
	}
}

func samePresence(a, b messaging.Presence) bool {
	return a.Kind == b.Kind && slices.Equal(a.Readers, b.Readers)
}
