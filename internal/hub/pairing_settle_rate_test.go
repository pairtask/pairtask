package hub

import (
	"fmt"
	"testing"
	"time"
)

// However an inviter's answers and failures mix, a join that waits for long
// is tried about once an hour (#788).
func TestSettleRateHoldsForMixedResults(t *testing.T) {
	// One pass in every: 1 always hears "pending", 0 always fails.
	for _, every := range []int{0, 1, 2, 4, 8, 16} {
		t.Run(fmt.Sprintf("answered-one-in-%d", every), func(t *testing.T) {
			if n := settlePassesOnDayTwo(every); n < 20 || n > 24 {
				t.Errorf("%d tries on the second day, want about one an hour", n)
			}
		})
	}
}

// settlePassesOnDayTwo runs the schedule for two days on the worker's ticks.
func settlePassesOnDayTwo(every int) int {
	const day = 24 * time.Hour
	var s settleState
	s.init()
	start, passes, late := time.Now(), 0, 0
	for at := SettleInterval; at <= 2*day; at += SettleInterval {
		now := start.Add(at)
		if !s.due("join", now) {
			continue
		}
		s.record(settleItem{id: "join", automatic: true}, mixedCause(passes, every), now)
		passes++
		if at > day {
			late++
		}
	}
	return late
}

func mixedCause(pass, every int) string {
	if every > 0 && pass%every == 0 {
		return ""
	}
	return "timeout"
}
