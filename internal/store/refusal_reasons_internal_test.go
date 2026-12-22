package store

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Every reason this side can refuse a message for carries its class on the
// wire. not_member didn't, and a peer read the classless refusal as a
// protocol error and stopped syncing at that message (2026-12-22).
func TestEveryInboundRefusalReasonHasItsClass(t *testing.T) {
	for _, check := range inboundChecks {
		if r := messaging.Refuse(check.reason); !r.Valid() {
			t.Errorf("refusal for %q has no class: %+v", check.reason, r)
		}
	}
}
