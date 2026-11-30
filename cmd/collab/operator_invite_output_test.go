package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The invite's link is the pairtask:// one until pairtask.ai/p is served;
// --json still carries both.
func TestAnInvitePrintsItsAppLinkOnly(t *testing.T) {
	var out bytes.Buffer
	writeInvites(&out, &protocol.InviteResult{
		Invites: []protocol.InviteView{{ID: "ab", Kind: "one", MaxUses: 1, ExpiresAt: time.Now(), State: "active"}},
		WebLink: "https://pairtask.ai/p#v1.x", AppLink: "pairtask://pair#v1.x",
	})
	got := out.String()
	if !strings.Contains(got, "link: pairtask://pair#v1.x\n") {
		t.Fatalf("no app link:\n%s", got)
	}
	if strings.Contains(got, "https://pairtask.ai/p") {
		t.Fatalf("printed the web link before its page is served:\n%s", got)
	}
	if !strings.Contains(got, "pairtask operator pair list") {
		t.Fatalf("no hint on deciding requests:\n%s", got)
	}
}

func TestAListOfInvitesPrintsNoLink(t *testing.T) {
	var out bytes.Buffer
	writeInvites(&out, &protocol.InviteResult{Invites: []protocol.InviteView{{ID: "ab", Kind: "open", MaxUses: 5, ExpiresAt: time.Now(), State: "active"}}})
	if strings.Contains(out.String(), "link:") {
		t.Fatalf("a list printed a link:\n%s", out.String())
	}
}
