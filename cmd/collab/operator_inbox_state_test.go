package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The messages listing says when an inbox is in the way (#511), and
// nothing of it otherwise.
func TestMessagesSayWhenAnInboxIsInTheWay(t *testing.T) {
	var quiet bytes.Buffer
	writeInboxState(&quiet, &protocol.ContactMessagePage{Inbox: &protocol.InboxLoadView{Waiting: 199, Limit: 256}})
	if quiet.Len() != 0 {
		t.Fatalf("said something below the mark:\n%s", quiet.String())
	}
	var out bytes.Buffer
	writeInboxState(&out, &protocol.ContactMessagePage{
		Inbox: &protocol.InboxLoadView{Waiting: 200, Limit: 256},
		Held:  &protocol.HeldView{Reason: protocol.HeldInboxFull, Queued: 11, Since: time.Now()},
	})
	got := out.String()
	for _, want := range []string{"Held: their inbox is full. 11 of your messages wait since", "Inbox: 200 of 256 messages from them are neither read nor acknowledged"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}
