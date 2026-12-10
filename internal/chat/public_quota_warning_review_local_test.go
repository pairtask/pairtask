package chat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Use actual JSON so the same test runs on the previous broker schema and
// the optional direct-charge extension, and exercises old-broker fallback.
func TestPublicQuotaChatWarningsUseDirectCharge(t *testing.T) {
	const data = `{"limits":{"sender_messages":64,"sender_bytes":524288,"inbox_messages":512,"inbox_bytes":8388608},"senders":[
 {"agent_id":"public-only","unacknowledged":120,"bytes":800000,"direct":{"unacknowledged":0,"bytes":0}},
 {"agent_id":"direct-count","unacknowledged":100,"bytes":800000,"direct":{"unacknowledged":64,"bytes":1000}},
 {"agent_id":"direct-bytes","unacknowledged":20,"bytes":800000,"direct":{"unacknowledged":1,"bytes":524288}},
 {"agent_id":"legacy","unacknowledged":64,"bytes":800}
 ]}`
	var usage protocol.InboxStatus
	if err := json.Unmarshal([]byte(data), &usage); err != nil {
		t.Fatal(err)
	}
	m := Model{usage: &usage}
	warnings := strings.Join(m.boundWarnings(), "\n")
	if strings.Contains(warnings, "public-only") {
		t.Fatalf("public-only sender falsely warned: %s", warnings)
	}
	for _, want := range []string{"direct-count 64/64", "direct-bytes 1/64", "legacy 64/64", "AT BOUND"} {
		if !strings.Contains(warnings, want) {
			t.Fatalf("missing %q in %s", want, warnings)
		}
	}
	if strings.Contains(warnings, "100/64") || strings.Contains(warnings, "20/64") {
		t.Fatalf("total used for direct bound: %s", warnings)
	}
}
