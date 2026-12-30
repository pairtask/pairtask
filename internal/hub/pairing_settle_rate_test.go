package hub

import (
	"fmt"
	"testing"
	"time"
)

// However an inviter's answers and failures mix, a join that waits for long
// is tried about once an hour (#788).
func TestSettleRateHoldsForMixedResults(t *testing.T) {
	const day = 24 * time.Hour
	// One pass in every: 1 always hears "pending", 0 always fails.
	for _, every := range []int{0, 1, 2, 4, 8, 16} {
		t.Run(fmt.Sprintf("answered-one-in-%d", every), func(t *testing.T) {
			var s settleState
			s.init()
			start, passes, late := time.Now(), 0, 0
			for at := SettleInterval; at <= 2*day; at += SettleInterval {
				now := start.Add(at)
				if !s.due("join", now) {
					continue
				}
				cause := "timeout"
				if every > 0 && passes%every == 0 {
					cause = ""
				}
				s.record(settleItem{id: "join", automatic: true}, cause, now)
				passes++
				if at > day {
					late++
				}
			}
			if late < 20 || late > 24 {
				t.Errorf("%d tries on the second day, want about one an hour", late)
			}
		})
	}
}
