package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"testing"
)

// A public message to everyone (to "*", the room or the Square) reaches the
// operator's inbox too, so the operator's history holds it as received: the
// page is well-formed, and reading it must not fail (incident 2026-12-02,
// "page holds a duplicate or malformed entry" in pk status).
func TestOperatorHistoryCLIAcceptsPublicMessagesToEveryone(t *testing.T) {
	public := historyCLIEntry(9, "public")
	historyCLIMessage(public)["to"] = "*"
	historyCLIMessage(public)["room"] = "pairtask-dev"
	page := historyCLIPage()
	historyCLIEntries(page["history"].(map[string]any))[0] = public
	path := statusSocket(t, func(c net.Conn) {
		var request map[string]json.RawMessage
		if json.NewDecoder(c).Decode(&request) != nil {
			return
		}
		json.NewEncoder(c).Encode(page)
	})
	var out, stderr bytes.Buffer
	code := run(context.Background(), []string{"operator", "history", "--socket", path, "--before", "10", "--upper", "10", "--limit", "2", "--json", "--timeout", "1s"}, &out, &stderr)
	if code != 0 {
		t.Fatalf("a public message made the history unreadable: %s", stderr.String())
	}
}
