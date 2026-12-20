package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestContactRetryTimerStaysWithTheOriginalConnectionAndTab(t *testing.T) {
	m := hostedModel()
	m.conv.selected = contactKey(homeKey)
	tick := retrySchedule{contact: homeKey, gen: m.gen}
	m.gen++
	if cmd := m.readRetrySchedule(tick); cmd != nil {
		t.Fatal("old connection's timer read the new connection")
	}
	tick.gen = m.gen
	m.conv.selected = allKey
	if cmd := m.readRetrySchedule(tick); cmd != nil {
		t.Fatal("timer followed the user to All")
	}
	m.conv.selected = contactKey(homeKey)
	m.readRetrySchedule(tick)
	if !m.requested(kindPairingQuiet, protocol.PairingOpList) {
		t.Fatal("did not read the schedule after a quiet failure")
	}
}

func TestContactRetrySharingStaysQualifiedUntilRecovery(t *testing.T) {
	thread := &contactThread{loaded: true, shared: []string{"ours"}}
	if got := sharingLine(thread, true); !strings.Contains(got, "not confirmed") || strings.Contains(got, "they share none") {
		t.Fatalf("no directory while disconnected: %q", got)
	}
	thread.directory = []string{"builder"}
	if got := sharingLine(thread, true); !strings.Contains(got, "last known agents: builder") {
		t.Fatalf("kept directory: %q", got)
	}
	if got := sharingLine(thread, false); !strings.Contains(got, "they share builder") || strings.Contains(got, "last known") {
		t.Fatalf("fresh directory: %q", got)
	}
}

func TestContactRetryNeverInterruptsManualCheck(t *testing.T) {
	m := hostedModel()
	c := &m.pairing.snapshot.Contacts[0]
	next := time.Now().Add(time.Hour)
	c.State = protocol.LinkUnreachable
	c.Summary = &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Dials: true, NextAt: &next, Failures: 6}}
	m.contacts.check = connectionCheck{contact: c.IdentityKey}
	m.contacts.opened = c.IdentityKey
	if cmd := m.retryOnOpen(c.IdentityKey, m.contacts.thread(c.IdentityKey)); cmd != nil || m.requested(kindContactRetry, c.IdentityKey) {
		t.Fatal("automatic retry competed with a manual check")
	}
}
