package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Stats counts a message by when it was stored here, so a view says so
// whenever that isn't when its writer says it was written.
func TestContactMessageViewSaysWhenItWasStored(t *testing.T) {
	written := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	stored := written.Add(26 * time.Hour)
	late := contactMessageView(messaging.Row{Message: messaging.Message{CreatedAt: written}, StoredAt: stored})
	if late.StoredAt == nil || !late.StoredAt.Equal(stored) || !late.CreatedAt.Equal(written) {
		t.Fatalf("a message stored later: created %v, stored %v", late.CreatedAt, late.StoredAt)
	}
	for _, at := range []time.Time{written, {}} {
		if v := contactMessageView(messaging.Row{Message: messaging.Message{CreatedAt: written}, StoredAt: at}); v.StoredAt != nil {
			t.Fatalf("stored %v is said as %v", at, v.StoredAt)
		}
	}
}
