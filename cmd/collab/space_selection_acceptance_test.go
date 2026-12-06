package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

const (
	selectionFirst  = "0123456789abcdef0123456789abcdef"
	selectionSecond = "0123ffffffffffffffffffffffffffff"
	selectionThird  = "fedcba9876543210fedcba9876543210"
)

func selectionPins() []protocol.SpacePin {
	return []protocol.SpacePin{
		{Space: selectionFirst, Name: "Engineering", Directory: "https://office.example"},
		{Space: selectionSecond, Name: "engineering", Directory: "https://home.example"},
		{Space: selectionThird, Name: "Design team", Directory: "https://design.example:8443"},
	}
}

func selectionRequests(t *testing.T, pins []protocol.SpacePin, states []protocol.SpaceMapStatus, selector string) (int, string, string, []protocol.SpaceRequest) {
	t.Helper()
	path, seen := pairingCLISocket(t, func(req map[string]any) map[string]any {
		var result protocol.SpaceResult
		switch decodeSpaceCLI(t, req).Op {
		case protocol.SpaceOpList:
			result.Pins = pins
		case protocol.SpaceOpMapStatus:
			if states == nil {
				return map[string]any{"type": protocol.TypeError, "code": protocol.ErrSpace, "detail": "status unavailable"}
			}
			result.Maps = states
		case protocol.SpaceOpMapShare:
			result.Shares = []string{"codex-1"}
		default:
			t.Errorf("unexpected space request: %v", req)
		}
		return map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": result}
	})
	args := []string{"space", "share", "codex-1", "--socket", path}
	if selector != "" {
		args = append(args, "--space", selector)
	}
	var out, stderr bytes.Buffer
	code := run(context.Background(), args, &out, &stderr)
	var ops []protocol.SpaceRequest
	for len(seen) > 0 {
		ops = append(ops, decodeSpaceCLI(t, <-seen))
	}
	return code, out.String(), stderr.String(), ops
}

func TestSpaceSelectionTargetsOneCanonicalID(t *testing.T) {
	pins := selectionPins()
	for _, tc := range []struct {
		name, selector, want string
		pins                 []protocol.SpacePin
	}{
		{"exact ID overrides duplicate names", selectionFirst, selectionFirst, pins},
		{"unique label", "design team", selectionThird, pins},
		{"unique prefix", "fedc", selectionThird, pins},
		{"single pin", "", selectionFirst, pins[:1]},
		{"full ID wins over a matching label", selectionFirst, selectionFirst, []protocol.SpacePin{pins[0], {Space: selectionThird, Name: selectionFirst}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr, ops := selectionRequests(t, tc.pins, nil, tc.selector)
			if code != 0 {
				t.Fatalf("exit %d: %q", code, stderr)
			}
			if !strings.Contains(out, "Listed in "+tc.want) {
				t.Fatalf("wrong output %q", out)
			}
			requireSpaceShareTarget(t, ops, tc.want)
		})
	}
}

func requireSpaceShareTarget(t *testing.T, ops []protocol.SpaceRequest, want string) {
	t.Helper()
	if len(ops) != 2 {
		t.Fatalf("want list then share, got %d requests", len(ops))
	}
	if ops[0].Op != protocol.SpaceOpList {
		t.Fatalf("wrong first request %v", ops[0])
	}
	if ops[1].Op != protocol.SpaceOpMapShare {
		t.Fatalf("wrong second request %v", ops[1])
	}
	if ops[1].Space != want {
		t.Fatalf("selector reached %q, want canonical ID %q", ops[1].Space, want)
	}
}

func TestSpaceSelectionAmbiguityNeverSharesAndListsOptions(t *testing.T) {
	pins := selectionPins()
	states := []protocol.SpaceMapStatus{{Space: selectionFirst, State: "active"}, {Space: selectionSecond, State: "pending"}, {Space: selectionThird, State: "expired"}}
	for _, tc := range []struct{ name, selector, want string }{
		{"no selection", "", "name the space with --space"},
		{"duplicate name", "engineering", "matches more than one"},
		{"ambiguous prefix", "0123", "matches more than one"},
		{"unknown name", "unknown", "no pinned space matches"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _, stderr, ops := selectionRequests(t, pins, states, tc.selector)
			if code == 0 {
				t.Fatal("ambiguous or missing selection succeeded")
			}
			for _, want := range []string{tc.want, `"Engineering" (` + selectionFirst + `) · office.example · active`, `"engineering" (` + selectionSecond + `) · home.example · pending`, `"Design team" (` + selectionThird + `) · design.example:8443 · expired`} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q lacks %q", stderr, want)
				}
			}
			requireSpaceSelectionReadOnly(t, ops)
		})
	}
}

func requireSpaceSelectionReadOnly(t *testing.T, ops []protocol.SpaceRequest) {
	t.Helper()
	if len(ops) != 2 {
		t.Fatalf("expected two read-only requests; got %d", len(ops))
	}
	if ops[0].Op != protocol.SpaceOpList || ops[1].Op != protocol.SpaceOpMapStatus {
		t.Fatalf("unexpected requests: %v", ops)
	}
}

func TestSpaceSelectionWhenStatusUnavailableStillListsPinnedOptions(t *testing.T) {
	pins := selectionPins()
	pins[0].Name = ""
	code, _, stderr, ops := selectionRequests(t, pins, nil, "")
	if code == 0 {
		t.Fatal("missing selection succeeded")
	}
	for _, want := range []string{selectionFirst, "office.example", "unknown", "Design team"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr %q lacks %q", stderr, want)
		}
	}
	requireSpaceSelectionReadOnly(t, ops)
}

// A resolved ID can disappear between the preview and the request's next
// list read. A caption equal to that ID must never redirect the command.
func TestSpaceSelectionFullIDNeverFallsBackToALabel(t *testing.T) {
	pins := []protocol.SpacePin{{Space: selectionThird, Name: selectionFirst, Directory: "https://design.example"}}
	code, _, stderr, ops := selectionRequests(t, pins, nil, selectionFirst)
	if code == 0 {
		t.Fatal("absent full ID resolved to an unrelated label")
	}
	if !strings.Contains(stderr, "no pinned space matches") {
		t.Fatalf("unexpected refusal %q", stderr)
	}
	requireSpaceSelectionReadOnly(t, ops)
}

func TestSpaceSelectionNoPinsDoesNotQueryStatus(t *testing.T) {
	code, _, stderr, ops := selectionRequests(t, nil, nil, "")
	if code == 0 {
		t.Fatal("no pins succeeded")
	}
	if !strings.Contains(stderr, "pinned spaces:\n  none") {
		t.Fatalf("unexpected refusal %q", stderr)
	}
	if len(ops) != 1 || ops[0].Op != protocol.SpaceOpList {
		t.Fatalf("unexpected requests %v", ops)
	}
}

// A caption and a prefix both match: neither convenience gets precedence.
func TestSpaceSelectionLabelAndPrefixCollisionRefuses(t *testing.T) {
	pins := []protocol.SpacePin{{Space: selectionFirst, Name: "Engineering"}, {Space: selectionThird, Name: "0123"}}
	code, _, stderr, ops := selectionRequests(t, pins, nil, "0123")
	if code == 0 {
		t.Fatal("label/prefix collision was guessed")
	}
	if !strings.Contains(stderr, "matches more than one") {
		t.Fatalf("unexpected refusal %q", stderr)
	}
	requireSpaceSelectionReadOnly(t, ops)
}

// A short label is valid, but a one-character ID prefix is too easy to
// mistype for a command that acts on a space.
func TestSpaceSelectionRequiresFourHexDigitsForPrefix(t *testing.T) {
	pins := selectionPins()
	code, _, stderr, ops := selectionRequests(t, pins, nil, "f")
	if code == 0 {
		t.Fatal("one-character prefix selected a space")
	}
	if !strings.Contains(stderr, "at least 4 hex characters") {
		t.Fatalf("unexpected refusal %q", stderr)
	}
	requireSpaceSelectionReadOnly(t, ops)
	pins[0].Name = "f"
	code, _, stderr, ops = selectionRequests(t, pins, nil, "F")
	if code != 0 {
		t.Fatalf("short exact label refused: %q", stderr)
	}
	requireSpaceShareTarget(t, ops, selectionFirst)
}
