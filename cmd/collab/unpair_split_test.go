package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A broker from before unpair and block were split (#507) serves unpair,
// and its unpair also blocks the workspace in every space. This command
// no longer promises that, so it sends such a broker no unpair, block or
// allow: only the read that showed what it serves.
func TestABrokerBeforeTheSplitGetsNoUnpairBlockOrAllow(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	for _, args := range [][]string{
		{"unpair", key, "--confirm", key},
		{"block", key, "--confirm", key},
		{"allow", key},
	} {
		t.Run(args[0], func(t *testing.T) {
			path, requests := pairingCLISocket(t, func(req map[string]any) map[string]any {
				snapshot := map[string]any{"unpair_available": true, "contacts": []any{map[string]any{"identity_key": key, "name": "Peer", "confirmed": true, "pairing_epoch": 7}}}
				if req["type"] == protocol.TypeOperatorPairing {
					return map[string]any{"type": protocol.TypeOperatorPairingResult, "pairing_result": snapshot}
				}
				return map[string]any{"type": protocol.TypeOperatorContactResult, "contact_op": req["contact_op"], "contact_key": key, "message_id": req["message_id"],
					"contact_unpaired": map[string]any{"changed": true, "generation": 8, "epoch": 7, "unpaired_at": "2026-11-07T06:00:00Z"}, "pairing_result": snapshot}
			})
			var out, stderr bytes.Buffer
			code := run(context.Background(), append(append([]string{"operator", "peer"}, args...), "--socket", path), &out, &stderr)
			if code == 0 {
				t.Fatalf("sent to a broker before the split:\n%s", out.String())
			}
			if !strings.Contains(stderr.String(), "also blocks") || !strings.Contains(stderr.String(), "nothing sent") {
				t.Fatalf("doesn't say why: %s", stderr.String())
			}
			unpairCLINoMutation(t, requests)
		})
	}
}
