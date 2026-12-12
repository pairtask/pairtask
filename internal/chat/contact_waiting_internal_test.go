package chat

import (
	"testing"
	"time"
)

// The wait timer (#437): a message change in a conversation not read arms
// it for when a message queued now could have waited waitTold; a deadline
// already past waits waitRetry, so a failing read is never asked for in a
// loop; a later deadline doesn't replace an earlier timer; and a timer
// replaced by another does nothing.
func TestTheWaitTimerIsArmedOnceAndNeverLoops(t *testing.T) {
	now := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	m := &Model{opts: Options{Now: func() time.Time { return now }}}
	if m.waitChanged("peer") == nil || !m.waitDue.Equal(now.Add(waitTold+time.Second)) {
		t.Fatalf("a change didn't arm the timer: %v", m.waitDue)
	}
	armed := m.waitDue
	m.noteDue(now.Add(time.Hour))
	if m.armWaitCheck() != nil || !m.waitDue.Equal(armed) {
		t.Fatal("a later wait replaced the earlier timer")
	}
	if m.onWaitCheck(waitCheck{due: armed.Add(time.Minute)}) != nil {
		t.Fatal("a replaced timer did something")
	}

	now = armed.Add(time.Second) // the timer fired; its read failed, nothing newer came
	m.waitDue = time.Time{}
	m.nextWait = armed.Add(-time.Second)
	if m.armWaitCheck() == nil || !m.waitDue.Equal(now.Add(waitRetry)) {
		t.Fatalf("a past deadline is retried at %v, want %v", m.waitDue, now.Add(waitRetry))
	}
}
