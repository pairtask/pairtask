package chat_test

import "testing"

func TestReviewBadPersonBatch(t *testing.T) {
	h, contact := roomCopyHarness(t, 7, 6)
	v2Command(h, "/rooms engineering add-person "+contact+" not-a-real-machine")
	if h.m.State().InFlight != 0 {
		t.Errorf("unknown machine leaves %d request(s) in flight, status %q", h.m.State().InFlight, h.m.State().Status)
	}
}
