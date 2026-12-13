package bridge

import (
	"strings"
	"testing"
	"time"
)

// #622 with #437: a deadline's reminder goes to one agent there or its
// operator, so expected_by never goes with a room post or an answer sent
// without to; those still go without one.
func TestExpectedByNeedsANamedRecipient(t *testing.T) {
	due := time.Now().Add(time.Hour)
	for name, r := range map[string]SendRequest{
		"room post": {Workspace: "studio", Room: "engineering", Text: "t", ExpectedBy: &due},
		"answer":    {Workspace: "studio", InReplyTo: "parent", Text: "t", ExpectedBy: &due},
	} {
		if _, err := r.message(); err == nil || !strings.Contains(err.Error(), "set workspace and to") {
			t.Fatalf("%s with expected_by: %v", name, err)
		}
		r.ExpectedBy = nil
		if _, err := r.message(); err != nil {
			t.Fatalf("%s without expected_by: %v", name, err)
		}
	}
	named := SendRequest{Workspace: "studio", To: "worker", Text: "t", ExpectedBy: &due}
	if _, err := named.message(); err != nil {
		t.Fatalf("named request: %v", err)
	}
}
