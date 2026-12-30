package hub

import (
	"context"
	"database/sql"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

// One contact this side dials comes after several it doesn't dial, in the
// order the store lists them. Each tick finds all of them due.
func TestContactsThisSideDoesNotDialKeepNoOneWaiting(t *testing.T) {
	f := newAddressFixture(t)
	var keys []string
	for i := range 3 * messageSyncs {
		keys = append(keys, messageWorkerContact(t, f.h, i+1))
	}
	slices.Sort(keys)
	last := keys[len(keys)-1]
	db, err := sql.Open("sqlite", strings.TrimSuffix(f.h.store.PeerDir(), ".peer"))
	messageWorkerOK(t, err)
	defer db.Close()
	_, err = db.Exec(`UPDATE peer_contacts SET destination='' WHERE identity_key<>?`, last)
	messageWorkerOK(t, err)
	tick, dialed := make(chan time.Time), make(chan string, 1)
	f.h.SetPairing(PairingConfig{Clock: time.Now, MessageTick: tick, Dial: func(_ context.Context, d string) (net.Conn, error) {
		select {
		case dialed <- d:
		default:
		}
		return nil, context.DeadlineExceeded
	}})
	go f.h.Run(f.ctx)
	t.Cleanup(func() { f.cancel(); addressAwait(t, f.h.Done()) })
	f.h.startMessageWorker(f.ctx)
	for range 10 {
		select {
		case <-dialed:
			return
		case tick <- time.Now():
			time.Sleep(50 * time.Millisecond)
		}
	}
	t.Fatal("ten passes, and the one contact this side dials never had its turn")
}

// poolRun is a pool whose sessions say when they start and wait to be ended.
type poolRun struct {
	pool    syncPool
	started chan string
	end     chan struct{}
}

func newPoolRun() *poolRun {
	return &poolRun{pool: newSyncPool(), started: make(chan string, 64), end: make(chan struct{})}
}

func (r *poolRun) job(key string) syncJob {
	return syncJob{key: key, run: func() { r.started <- key; <-r.end }}
}

// take is the keys of the next n sessions to start, sorted.
func (r *poolRun) take(t *testing.T, n int) []string {
	t.Helper()
	var keys []string
	for range n {
		keys = append(keys, addressAwait(t, r.started))
	}
	slices.Sort(keys)
	return keys
}

// endOne ends a session and fills its slot, as the worker's loop does.
func (r *poolRun) endOne(t *testing.T) {
	t.Helper()
	r.end <- struct{}{}
	addressAwait(t, r.pool.freed)
	r.pool.fill()
}

func TestSessionsWaitInLineAndAskedOnesGoFirst(t *testing.T) {
	r := newPoolRun()
	defer func() { close(r.end); r.pool.wg.Wait() }()
	for _, key := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		r.pool.add(r.job(key))
	}
	messageSyncEqual(t, strings.Join(r.take(t, messageSyncs), ""), "abcd")
	r.pool.add(r.job("e")) // it waits already
	r.pool.ask(r.job("g")) // somebody has something for g now
	r.pool.ask(r.job("g"))
	r.pool.add(r.job("g"))
	messageSyncEqual(t, len(r.started), 0)
	for _, want := range []string{"g", "e", "f"} {
		r.endOne(t)
		messageSyncEqual(t, r.take(t, 1)[0], want)
	}
	messageSyncEqual(t, len(r.pool.asked)+len(r.pool.due), 0)
	messageSyncEqual(t, len(r.pool.slots), messageSyncs)
}
