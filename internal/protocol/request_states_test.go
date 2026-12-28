package protocol

import "testing"

// A review state is either being worked on or ended, or else still open and
// told by the acknowledgment; none is both.
func TestNoReviewStateIsWorkedOnAndEnded(t *testing.T) {
	for _, state := range workingStates {
		if endedReviews[state] != "" {
			t.Errorf("%s reads as being worked on and as ended", state)
		}
	}
}
