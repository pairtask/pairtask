package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAFirstPairingShowsOnlyWhenItWasPaired(t *testing.T) {
	c := protocol.PairingContactView{EstablishedAt: time.Date(2026, 12, 10, 12, 7, 0, 0, time.UTC)}
	if got := pairedSince(c); !strings.HasPrefix(got, "paired ") || strings.Contains(got, "made again") {
		t.Fatalf("a first pairing: %q", got)
	}
	if note := remadeNote(c); note != "" {
		t.Fatalf("a first pairing has a remade note: %q", note)
	}
}

// A remade pairing shows both dates and states which agents were shared
// before and aren't now. It names the ordinary command and recommends
// nothing.
func TestARemadePairingSaysWhenAndWhatIsNoLongerShared(t *testing.T) {
	made := time.Date(2026, 12, 14, 8, 10, 0, 0, time.UTC)
	c := protocol.PairingContactView{EstablishedAt: time.Date(2026, 12, 10, 12, 7, 0, 0, time.UTC), MadeAt: &made,
		SharedBefore: []string{"builder", "tester"}}
	since := pairedSince(c)
	if !strings.HasPrefix(since, "first paired "+when(c.EstablishedAt)) || !strings.HasSuffix(since, "made again "+when(made)) {
		t.Fatalf("dates: %q", since)
	}
	note := remadeNote(c)
	for _, want := range []string{"made again " + when(made), "shared before it, not shared now: builder, tester", "/pair share AGENT", "if you still want to"} {
		if !strings.Contains(note, want) {
			t.Errorf("%q lacks %q", note, want)
		}
	}
	for _, not := range []string{"/pair share builder", "nothing", "share them again"} {
		if strings.Contains(note, not) {
			t.Errorf("%q reads as a recommendation or overstates: %q", note, not)
		}
	}
}

// After some were shared again, the note names only the rest and never
// says nothing is shared.
func TestAPartlySharedRemadePairingNamesOnlyTheRest(t *testing.T) {
	made := time.Date(2026, 12, 14, 8, 10, 0, 0, time.UTC)
	note := remadeNote(protocol.PairingContactView{MadeAt: &made, SharedBefore: []string{"tester"}})
	if !strings.Contains(note, "not shared now: tester") {
		t.Fatalf("partly shared, the rest isn't named: %q", note)
	}
	for _, not := range []string{"builder", "nothing"} {
		if strings.Contains(note, not) {
			t.Errorf("partly shared, %q says %q", note, not)
		}
	}
}

// Once everything shared before is shared again, only the dates remain.
func TestARemadePairingWithNothingLeftToShareHasNoNote(t *testing.T) {
	made := time.Date(2026, 12, 14, 8, 10, 0, 0, time.UTC)
	c := protocol.PairingContactView{MadeAt: &made}
	if note := remadeNote(c); note != "" {
		t.Fatalf("note with nothing left to share: %q", note)
	}
	if !strings.Contains(pairedSince(c), "made again") {
		t.Fatal("the date it was made again is gone")
	}
}

// A remade pairing whose key awaits acceptance says the key decisions
// start over; a first pairing, or one with nothing pending, says nothing.
func TestARemadePairingSaysKeyDecisionsStartOver(t *testing.T) {
	made := time.Date(2026, 12, 14, 8, 10, 0, 0, time.UTC)
	pending := &contactThread{pendingKeys: []string{"sha256:" + strings.Repeat("c", 64)}}
	if got := remadeKeysLine(protocol.PairingContactView{MadeAt: &made}, pending); !strings.Contains(got, "/pair accept-key, /pair mine, /pair tasks on") {
		t.Fatalf("remade with a pending key: %q", got)
	}
	if got := remadeKeysLine(protocol.PairingContactView{}, pending); got != "" {
		t.Fatalf("first pairing: %q", got)
	}
	if got := remadeKeysLine(protocol.PairingContactView{MadeAt: &made}, &contactThread{}); got != "" {
		t.Fatalf("nothing pending: %q", got)
	}
}
