package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #557: each contact says how it was paired, by a team space or directly.
func TestContactsSayHowEachWasPaired(t *testing.T) {
	var out bytes.Buffer
	writeContacts(&out, &protocol.PairingSnapshot{ContactsTotal: 2, Contacts: []protocol.PairingContactView{
		{IdentityKey: "sha256:aa", Name: "bob-sandbox", Confirmed: true, SpaceManaged: true},
		{IdentityKey: "sha256:bb", Name: "home-mac", Confirmed: true},
	}})
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("contacts: %q", out.String())
	}
	if !strings.HasSuffix(lines[1], "confirmed  via space") {
		t.Fatalf("a space-managed contact reads %q", lines[1])
	}
	if !strings.HasSuffix(lines[2], "confirmed  direct") {
		t.Fatalf("a direct contact reads %q", lines[2])
	}
}
