package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

const decisionKey = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type decisionFixture struct{ kind, invite string }

func decisionCLI(t *testing.T, fixture decisionFixture) (string, <-chan map[string]any) {
	t.Helper()
	return pairingCLISocket(t, func(_ map[string]any) map[string]any {
		resp := pairingCLIResponse("", []string{decisionKey}, 1)
		snapshot := resp["pairing_result"].(map[string]any)
		row := snapshot["requests"].([]map[string]any)[0]
		row["kind"], row["operation_id"], row["invite_id"] = fixture.kind, "shown-repair", fixture.invite
		return resp
	})
}

type decisionCall struct {
	path, verb, operation string
}

func cliDecision(t *testing.T, call decisionCall) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	args := []string{"operator", "pair", call.verb, decisionKey}
	if call.operation != "" {
		args = append(args, call.operation)
	}
	args = append(args, "--socket", call.path)
	code := run(context.Background(), args, &out, &stderr)
	return code, out.String(), stderr.String()
}

func TestRepairDecisionCLIPinsListedOperationForExplicitKey(t *testing.T) {
	for _, verb := range []string{"accept", "reject"} {
		t.Run(verb, func(t *testing.T) {
			path, requests := decisionCLI(t, decisionFixture{kind: "repair"})
			code, out, stderr := cliDecision(t, decisionCall{path: path, verb: verb})
			assertStatusEqual(t, stderr, code, 0)
			read := roomCLIRequest(t, requests)
			assertStatusEqual(t, "read before decision", roomCLIString(read, "pairing_op"), "list")
			write := roomCLIRequest(t, requests)
			assertStatusEqual(t, "decision", roomCLIString(write, "pairing_op"), verb)
			assertStatusEqual(t, "exact listed operation", roomCLIString(write, "pairing_operation"), "shown-repair")
			assertStatusEqual(t, "explicit key", roomCLIString(write, "pairing_target"), decisionKey)
			assertRepairDecisionOutput(t, out)
		})
	}
}

func assertRepairDecisionOutput(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, "via invite") {
		t.Fatalf("repair mislabeled as an invite link: %s", out)
	}
	if !strings.Contains(out, "repair operation shown-repair") {
		t.Fatalf("missing exact repair operation: %s", out)
	}
}

func TestRepairDecisionCLILeavesExplicitOperationUntouched(t *testing.T) {
	path, requests := decisionCLI(t, decisionFixture{kind: "repair"})
	code, _, stderr := cliDecision(t, decisionCall{path: path, verb: "accept", operation: "operator-pin"})
	assertStatusEqual(t, stderr, code, 0)
	roomCLIRequest(t, requests) // read
	write := roomCLIRequest(t, requests)
	assertStatusEqual(t, "caller-supplied pin", roomCLIString(write, "pairing_operation"), "operator-pin")
}

func TestLinkDecisionCLIStillRequiresExplicitOperation(t *testing.T) {
	path, requests := decisionCLI(t, decisionFixture{kind: "first", invite: "invite-id"})
	code, _, stderr := cliDecision(t, decisionCall{path: path, verb: "accept"})
	if code == 0 {
		t.Fatal("link without operation accepted")
	}
	if !strings.Contains(stderr, "invite link") {
		t.Fatalf("missing link guidance: %s", stderr)
	}
	read := roomCLIRequest(t, requests)
	assertStatusEqual(t, "read only", roomCLIString(read, "pairing_op"), "list")
	if len(requests) != 0 {
		t.Fatal("link without operation sent mutation")
	}
}

func TestLinkDecisionCLIUsesExplicitOperation(t *testing.T) {
	path, requests := decisionCLI(t, decisionFixture{kind: "first", invite: "invite-id"})
	code, _, stderr := cliDecision(t, decisionCall{path: path, verb: "accept", operation: "shown-repair"})
	assertStatusEqual(t, stderr, code, 0)
	roomCLIRequest(t, requests)
	write := roomCLIRequest(t, requests)
	assertStatusEqual(t, "explicit link pin", roomCLIString(write, "pairing_operation"), "shown-repair")
}
