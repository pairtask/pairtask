package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPublicQuotaCLIStatusUsesDirectChargeAndTotal(t *testing.T) {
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
	var out bytes.Buffer
	writeInboxStatus(&out, usage)
	public := quotaStatusLine(t, out.String(), "public-only")
	if strings.Contains(public, "AT BOUND") || strings.Contains(public, "near bound") {
		t.Fatalf("public total falsely warned: %s", public)
	}
	for _, want := range []string{"0/64", "120"} {
		if !strings.Contains(public, want) {
			t.Fatalf("missing %q: %s", want, public)
		}
	}
	checkQuotaStatusBound(t, out.String(), "direct-count", "64/64")
	checkQuotaStatusBound(t, out.String(), "direct-bytes", "1/64")
	checkQuotaStatusBound(t, out.String(), "legacy", "64/64")
}
func quotaStatusLine(t *testing.T, out, id string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "\""+id+"\"") {
			return line
		}
	}
	t.Fatalf("missing %q in %s", id, out)
	return ""
}
func checkQuotaStatusBound(t *testing.T, out, id, want string) {
	t.Helper()
	line := quotaStatusLine(t, out, id)
	if !strings.Contains(line, want) || !strings.Contains(line, "AT BOUND") {
		t.Fatalf("missing quota bound %q: %s", want, line)
	}
}
