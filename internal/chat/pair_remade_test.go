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

// A remade pairing shows both dates, says nothing is shared now, lists
// what was shared before and gives the command that shares it again.
func TestARemadePairingSaysWhenAndHowToShareAgain(t *testing.T) {
	made := time.Date(2026, 12, 14, 8, 10, 0, 0, time.UTC)
	c := protocol.PairingContactView{EstablishedAt: time.Date(2026, 12, 10, 12, 7, 0, 0, time.UTC), MadeAt: &made,
		SharedBefore: []string{"builder", "tester"}}
	since := pairedSince(c)
	if !strings.HasPrefix(since, "first paired "+when(c.EstablishedAt)) || !strings.HasSuffix(since, "made again "+when(made)) {
		t.Fatalf("dates: %q", since)
	}
	note := remadeNote(c)
	for _, want := range []string{"made again " + when(made), "nothing you shared before is shared now", "you shared builder, tester", "/pair share builder tester"} {
		if !strings.Contains(note, want) {
			t.Errorf("%q lacks %q", note, want)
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
