package hub

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/space"
)

// Run the actual message jobs against a busy transport. Only the clock
// and the dial are controlled. Nothing ticks in the background.
type capacityFixture struct {
	*addressFixture
	now    time.Time
	calls  int
	waits  []time.Duration
	alarms []func()
}

func busyContact(t *testing.T, refusal error) *capacityFixture {
	t.Helper()
	f := &capacityFixture{addressFixture: newAddressFixture(t), now: time.Now()}
	f.joined(t)
	clock := func() time.Time { return f.now }
	f.h.SetPairing(PairingConfig{Clock: clock, Dial: func(context.Context, string) (net.Conn, error) {
		f.calls++
		return nil, refusal
	}})
	f.h.SetSpaceTiming(SpaceTiming{Now: clock, After: func(wait time.Duration, fire func()) func() bool {
		f.waits = append(f.waits, wait)
		f.alarms = append(f.alarms, fire)
		return func() bool { return true }
	}})
	return f
}

func (f *capacityFixture) fire(i int) {
	f.now = f.now.Add(f.waits[i])
	f.alarms[i]()
	f.h.pair.workers.Wait()
}

func (f *capacityFixture) run(t *testing.T) {
	t.Helper()
	jobs := f.h.askedJobs(f.ctx)
	messageSyncEqual(t, len(jobs), 1)
	jobs[0].run()
}

// knocks makes the contact one this side only knocks at, with a message
// waiting for it.
func (f *capacityFixture) knocks(t *testing.T) {
	t.Helper()
	f.invited(t)
	_, err := f.h.store.PeerMessages().Queue(f.ctx, messaging.Outgoing{Contact: f.key, ID: "queued", Text: "waiting", Now: f.now})
	messageWorkerOK(t, err)
	messageSyncEqual(t, f.h.answersOnly(f.contact(t)), true)
}

// retriesTwice: a refused request is tried again after 1–2 and 4–8 seconds,
// then left to the usual poll.
func (f *capacityFixture) retriesTwice(t *testing.T) {
	t.Helper()
	f.h.SyncMessages(f.key)
	f.run(t)
	for i, least := range []time.Duration{time.Second, 4 * time.Second} {
		messageSyncEqual(t, len(f.alarms), i+1)
		messageSyncEqual(t, f.waits[i] >= least && f.waits[i] < 2*least, true)
		messageSyncEqual(t, len(f.h.askedJobs(f.ctx)), 0)
		f.fire(i)
		f.run(t)
	}
	messageSyncEqual(t, f.calls, 3)
	messageSyncEqual(t, len(f.alarms), 2)
	messageSyncEqual(t, len(f.h.askedJobs(f.ctx)), 0)
}

// A direct dial and a knock both retry, even without the next poll.
func TestBusyMachineRetriesRequestedWork(t *testing.T) {
	for _, refusal := range []error{space.ErrRelayDeclined, space.RelayRefusal{Reason: space.RelayWorkspaceFull}} {
		t.Run("dial_"+relayRefusal(refusal), func(t *testing.T) { busyContact(t, refusal).retriesTwice(t) })
		t.Run("knock_"+relayRefusal(refusal), func(t *testing.T) {
			f := busyContact(t, refusal)
			f.knocks(t)
			f.retriesTwice(t)
		})
	}
}

func TestBusyMachineKeepsTheUsualBackoff(t *testing.T) {
	for _, err := range []error{
		space.ErrRelayOffline, space.ErrRelayFull,
		space.RelayRefusal{Reason: space.RelayTooManyAttempts},
		space.RelayRefusal{Reason: space.RelayIsFull},
		space.RelayRefusal{Reason: space.RelaySpaceFull},
	} {
		f := busyContact(t, err)
		f.h.SyncMessages(f.key)
		f.run(t)
		messageSyncEqual(t, f.calls, 1)
		messageSyncEqual(t, len(f.alarms), 0)
	}
	f := busyContact(t, space.ErrRelayDeclined)
	f.h.syncContact(f.ctx, f.key) // periodic
	messageSyncEqual(t, f.calls, 1)
	messageSyncEqual(t, len(f.alarms), 0)
}

func TestBusyMachineSharesAllowanceAndForgetsOldWork(t *testing.T) {
	f := busyContact(t, space.ErrRelayDeclined)
	c := f.contact(t)
	began := f.now
	d := f.h.door(f.key)
	for range 4 {
		d.retryCapacity(f.ctx, c, false)
	}
	messageSyncEqual(t, len(f.alarms), 1)
	d.roundTaken()
	f.fire(0)
	messageSyncEqual(t, len(f.h.askedJobs(f.ctx)), 0)
	for i := range 10 {
		other := c
		other.IdentityKey = fmt.Sprint("another-", i)
		f.h.door(other.IdentityKey).retryCapacity(f.ctx, other, false)
	}
	messageSyncEqual(t, len(f.alarms), 8)
	f.now = began.Add(time.Minute)
	d.retryCapacity(f.ctx, c, false)
	messageSyncEqual(t, len(f.alarms), 9)
	hubPauseContact(t, f.h, f.key, true)
	f.fire(8)
	messageSyncEqual(t, len(f.h.askedJobs(f.ctx)), 0)
}
