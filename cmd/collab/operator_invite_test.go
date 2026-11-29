package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestInviteCreateRefusesAnAddressOnlyThisMachineReaches(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:7445", "localhost:7445", "[::1]:7445", "0.0.0.0:7445", "169.254.1.2:7445"} {
		var stderr bytes.Buffer
		_, _, code := parseOperatorInvite([]string{"create", "--address", addr}, &stderr)
		if code == -1 || !strings.Contains(stderr.String(), "only works on this machine") {
			t.Errorf("%s: code %d, %q", addr, code, stderr.String())
		}
	}
}

// inviteFields are the invite fields a parsed request carries.
type inviteFields struct {
	op, kind, target, destination string
	uses, hours                   int
}

func TestInviteArgumentsForEachOperation(t *testing.T) {
	addr, id := "100.101.7.12:7445", strings.Repeat("ab", 16)
	cases := map[string]struct {
		args []string
		want inviteFields
	}{
		"open":     {[]string{"create", "--address", addr, "--open", "--people", "5", "--days", "3"}, inviteFields{protocol.InviteOpCreate, "open", "", addr, 5, 72}},
		"one":      {[]string{"create", "--address", addr}, inviteFields{protocol.InviteOpCreate, "one", "", addr, 0, 0}},
		"withdraw": {[]string{"withdraw", id}, inviteFields{protocol.InviteOpWithdraw, "", id, "", 0, 0}},
	}
	for name, c := range cases {
		var stderr bytes.Buffer
		_, req, code := parseOperatorInvite(c.args, &stderr)
		if code != -1 {
			t.Fatalf("%s: exit %d: %s", name, code, stderr.String())
		}
		got := inviteFields{req.InviteOp, req.InviteKind, req.InviteTarget, req.InviteDestination, req.InviteUses, req.InviteHours}
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
	var stderr bytes.Buffer
	if _, _, code := parseOperatorInvite([]string{"forever"}, &stderr); code == -1 {
		t.Fatal("an unknown operation parsed")
	}
}
