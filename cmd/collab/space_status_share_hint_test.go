package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestSpaceStatusPromptsOnlyForKnownEmptyListings(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count any
		hint  bool
	}{
		{name: "known empty", count: 0, hint: true},
		{name: "has listings", count: 2},
		{name: "older broker"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := map[string]any{"space": commandSpaceID, "state": "active"}
			if tc.count != nil {
				st["listed_agent_count"] = tc.count
			}
			path, requests := pairingCLISocket(t, func(map[string]any) map[string]any {
				return map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{"maps": []any{st}}}
			})
			var out, stderr bytes.Buffer
			code := run(context.Background(), []string{"space", "status", "--socket", path}, &out, &stderr)
			spaceCommandCheck(t, code == 0 && stderr.Len() == 0, "exit %d, stderr %q", code, stderr.String())
			spaceCommandCheck(t, strings.Contains(out.String(), commandSpaceID), "missing space in %q", out.String())
			spaceCommandCheck(t, strings.Contains(out.String(), shareHint) == tc.hint, "want share hint=%t, stdout %q", tc.hint, out.String())
			req := decodeSpaceCLI(t, roomCLIRequest(t, requests))
			spaceCommandCheck(t, req.Op == protocol.SpaceOpMapStatus, "unexpected op %q", req.Op)
		})
	}
}

func TestSpaceStatusHintNamesOnlyTheSpaceWithNoListings(t *testing.T) {
	empty, listed := 0, 1
	status := statusList{
		{Space: selectionFirst, State: "active", ListedAgentCount: &listed},
		{Space: selectionThird, State: "active", ListedAgentCount: &empty},
	}
	out := status.String()
	spaceCommandCheck(t, strings.Count(out, "List your agents") == 1, "wrong hint count in %q", out)
	spaceCommandCheck(t, strings.Contains(out, "pairtask space share AGENT --space "+selectionThird+"."), "hint does not select the empty space: %q", out)
}
