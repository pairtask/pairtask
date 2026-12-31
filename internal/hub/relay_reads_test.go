package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
)

// Leave a receipt in the real outbox. The test dial never reaches the
// peer, so nothing else consumes it.
func (f *capacityFixture) queueRead(t *testing.T, agent bool) {
	t.Helper()
	store := f.h.store.PeerMessages()
	if agent {
		a := remoteHubClient(t, f.h, "reader", 12)
		m := remoteHubImported(t, f.h, f.key, a)
		messageWorkerOK(t, store.QueueAgentRead(f.ctx, m.MessageID, a.ID, time.Now()))
	} else {
		remoteHubStage(t, f.h, f.key, messaging.Message{ID: "post", N: 1})
		n, err := store.MarkRead(f.ctx, f.key, []string{"post"}, time.Now())
		messageWorkerOK(t, err)
		messageSyncEqual(t, n, 1)
	}
	messageSyncEqual(t, f.h.outbox(f.key, 0).readsWaiting(f.ctx), true)
}

func (f *capacityFixture) queueMessage(t *testing.T) {
	t.Helper()
	_, err := f.h.store.PeerMessages().Queue(f.ctx, messaging.Outgoing{Contact: f.key, ID: "queued", Text: "waiting", Now: f.now})
	messageWorkerOK(t, err)
}

func (f *capacityFixture) delay() time.Duration {
	return f.h.MessageSyncStatus(f.key).NextAt.Sub(f.now)
}

// After the two quick retries a busy host gets the next ordinary poll,
// once. A fourth refusal keeps all four failures and the usual backoff.
func TestBusyPeerGetsOneEarlierPoll(t *testing.T) {
	for _, c := range []struct {
		what   string
		queue  func(*capacityFixture)
		alarms int // a poll that finds a message has quick retries of its own (#816)
	}{
		{"a read of the operator", func(f *capacityFixture) { f.queueRead(t, false) }, 2},
		{"a read of an agent", func(f *capacityFixture) { f.queueRead(t, true) }, 2},
		{"a message", func(f *capacityFixture) { f.queueMessage(t) }, 3},
	} {
		f := busyContact(t, space.ErrRelayDeclined)
		c.queue(f)
		f.retriesTwice(t)
		wait := f.delay()
		if wait < time.Minute || wait >= 90*time.Second {
			t.Fatalf("with %s waiting, the next poll is in %v", c.what, wait)
		}
		f.now = f.now.Add(wait - time.Nanosecond)
		poll := f.h.dueSyncJob(f.ctx, f.key)
		poll.run()
		messageSyncEqual(t, f.calls, 3)
		f.now = f.now.Add(time.Nanosecond)
		poll.run()
		messageSyncEqual(t, f.calls, 4)
		messageSyncEqual(t, len(f.alarms), c.alarms)
		messageSyncEqual(t, f.h.MessageSyncStatus(f.key).Failures, 4)
		messageSyncEqual(t, f.delay() > 6*time.Minute, true)
	}
}

func TestReadPollLeavesOtherRefusalsAlone(t *testing.T) {
	idle := busyContact(t, space.ErrRelayDeclined)
	idle.retriesTwice(t)
	messageSyncEqual(t, idle.delay() > 3*time.Minute, true)
	full := busyContact(t, space.RelayRefusal{Reason: space.RelayWorkspaceFull})
	full.queueRead(t, true)
	full.retriesTwice(t)
	messageSyncEqual(t, full.delay() > 3*time.Minute, true)
	for _, refusal := range []error{space.ErrRelayOffline, space.ErrRelayFull, space.RelayRefusal{Reason: space.RelayTooManyAttempts}} {
		f := busyContact(t, refusal)
		f.queueRead(t, false)
		for range 3 {
			f.h.SyncMessages(f.key)
			f.run(t)
		}
		messageSyncEqual(t, len(f.alarms), 0)
		messageSyncEqual(t, f.delay() > 3*time.Minute, true)
	}
}

// Sessions may overlap: a busy result that is late with its look at the
// outbox must not shorten the pause a newer refusal has set.
func TestAnOlderBusyResultLeavesANewerPauseAlone(t *testing.T) {
	f := busyContact(t, space.ErrRelayDeclined)
	f.queueRead(t, false)
	f.retriesTwice(t)
	busy := syncOutcome{token: dialToken{gen: f.h.msgs.syncs[f.key].gen}, relay: protocol.RelayMachineBusy}
	newer := busy
	newer.failure, newer.relay = SyncOther, protocol.RelayTooManyAttempts
	d := f.h.door(f.key)
	d.do(func(*doorState) {
		s := f.h.msgs.syncs[f.key]
		s.Failures = capacityPerContact
		f.h.recordOn(s, newer.failure, false)
		s.RelayRefusal = newer.relay
	})
	pause := f.delay()
	d.pollEarlier(f.ctx, busy)
	messageSyncEqual(t, f.delay(), pause)
	messageSyncEqual(t, pause > 3*time.Minute, true)
}

// The earlier poll uses the ordinary schedule. It cannot wake an old
// contact or hold up an explicit request.
func TestReadPollYieldsToNewWork(t *testing.T) {
	f := busyReading(t)
	f.h.SyncMessages(f.key)
	f.run(t)
	messageSyncEqual(t, f.calls, 4)
	messageSyncEqual(t, f.delay() > 6*time.Minute, true)

	live := busyReading(t)
	l, ok := live.h.claimLive(live.key, true)
	messageSyncEqual(t, ok, true)
	defer live.h.releaseLive(live.key, l)
	live.h.SyncMessages(live.key)
	messageSyncEqual(t, len(l.wake), 1)
	live.h.recordServed(l)
	messageSyncEqual(t, live.h.MessageSyncStatus(live.key).Failures, 0)
	messageSyncEqual(t, live.delay(), MessageActiveInterval)
}

func busyReading(t *testing.T) *capacityFixture {
	t.Helper()
	f := busyContact(t, space.ErrRelayDeclined)
	f.queueRead(t, false)
	f.retriesTwice(t)
	return f
}

func TestReadPollObservesPauseAndUnpair(t *testing.T) {
	for _, unpair := range []bool{false, true} {
		f := busyReading(t)
		poll := f.h.dueSyncJob(f.ctx, f.key)
		f.now = f.now.Add(f.delay())
		if unpair {
			w := controlWorkerFixture{addressFixture: f.addressFixture}
			f.h.retireSync(f.key, w.unpair(t))
			messageSyncEqual(t, f.h.MessageSyncStatus(f.key).NextAt.IsZero(), true)
		} else {
			hubPauseContact(t, f.h, f.key, true)
		}
		poll.run()
		messageSyncEqual(t, f.calls, 3)
		messageSyncEqual(t, len(f.alarms), 2)
	}
}

func TestReadPollDoesNotFollowAnAddressChange(t *testing.T) {
	f := busyReading(t)
	f.acceptMove(t, store.AddressOp{ID: "move", Contact: f.key, Candidate: "new.example:7445", At: f.now})
	f.h.destinationMoved(f.contact(t))
	state := f.h.MessageSyncStatus(f.key)
	messageSyncEqual(t, state.NextAt.IsZero(), true)
	messageSyncEqual(t, state.Failures, 0)
	messageSyncEqual(t, len(f.h.askedJobs(f.ctx)), 1)
	messageSyncEqual(t, len(f.alarms), 2)
}
