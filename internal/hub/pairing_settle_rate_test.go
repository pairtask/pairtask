package hub

import (
	"testing"
	"time"
)

// However an inviter's answers and failures mix, a join that waits for long
// is tried about once an hour (#788).
func TestSettleRateHoldsForMixedResults(t *testing.T) {
	const day = 24 * time.Hour
	for name, cause := range map[string]func(pass int) string{
		"pending":     func(int) string { return "" },
		"failing":     func(int) string { return "timeout" },
		"alternating": func(pass int) string { return []string{"", "timeout"}[pass%2] },
		"mostly off":  func(pass int) string { return []string{"", "timeout", "timeout", "timeout"}[pass%4] },
	} {
		t.Run(name, func(t *testing.T) {
			var s settleState
			s.init()
			start, passes, late := time.Now(), 0, 0
			for at := SettleInterval; at <= 2*day; at += SettleInterval {
				now := start.Add(at)
				if !s.due("join", now) {
					continue
				}
				s.record(settleItem{id: "join", automatic: true}, cause(passes), now)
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
