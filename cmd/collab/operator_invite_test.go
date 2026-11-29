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

func TestInviteArgumentsForEachOperation(t *testing.T) {
	var stderr bytes.Buffer
	_, req, code := parseOperatorInvite([]string{"create", "--address", "100.101.7.12:7445", "--open", "--people", "5", "--days", "3"}, &stderr)
	if code != -1 || req.InviteKind != "open" || req.InviteUses != 5 || req.InviteHours != 72 || req.InviteDestination != "100.101.7.12:7445" {
		t.Fatalf("open invite: %d %+v %s", code, req, stderr.String())
	}
	_, req, code = parseOperatorInvite([]string{"create", "--address", "100.101.7.12:7445"}, &stderr)
	if code != -1 || req.InviteKind != "one" || req.InviteUses != 0 {
		t.Fatalf("one-person invite: %+v", req)
	}
	_, req, code = parseOperatorInvite([]string{"withdraw", strings.Repeat("ab", 16)}, &stderr)
	if code != -1 || req.InviteOp != protocol.InviteOpWithdraw || req.InviteTarget != strings.Repeat("ab", 16) {
		t.Fatalf("withdraw: %+v", req)
	}
	if _, _, code = parseOperatorInvite([]string{"forever"}, &stderr); code == -1 {
		t.Fatal("an unknown operation parsed")
	}
}
