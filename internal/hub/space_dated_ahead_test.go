package hub

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

// rereadTimer is a timer the hub started and hasn't been told to stop.
type rereadTimer struct {
	wait time.Duration
	f    func()
}

// aheadFixture is a space whose directory has a newer map, dated ahead of
// this machine's clock, with the timers the hub starts from now on.
type aheadFixture struct {
	*spaceOutageFixture
	timers map[int]rereadTimer
	next   pairbook.SignedSpaceMap
}

func newAheadFixture(t *testing.T, ahead time.Duration) *aheadFixture {
	t.Helper()
	f := &aheadFixture{spaceOutageFixture: newPausedSpaceFixture(t, addressPeer(t)), timers: map[int]rereadTimer{}}
	started := 0
	f.hub.SetSpaceTiming(SpaceTiming{Now: func() time.Time { return f.now }, After: func(d time.Duration, run func()) func() bool {
		started++
		id := started
		f.timers[id] = rereadTimer{d, run}
		return func() bool { delete(f.timers, id); return true }
	}})
	f.hub.refresher = &spaceRefresher{ctx: f.ctx, kick: make(chan struct{}, 1), cancel: func() {}}
	f.serve(ahead)
	return f
}

// serve puts the next version in the directory, dated ahead of this clock.
func (f *aheadFixture) serve(ahead time.Duration) {
	m := f.mapBefore.SpaceMap
	m.Version = max(m.Version, f.next.Version) + 1
	m.IssuedAt, m.ExpiresAt = f.now.Add(ahead).UnixMilli(), f.now.Add(ahead+time.Hour).UnixMilli()
	f.next = pairbook.SignSpaceMap(hubSpaceKey("retire owner"), m)
	f.directory.maps[m.Space] = f.next
}

func (f *aheadFixture) refused(t *testing.T) {
	t.Helper()
	if err := f.hub.RefreshSpace(f.ctx, f.next.Space); !errors.Is(err, pairbook.ErrNotYetValid) {
		t.Fatalf("a map dated ahead: %v", err)
	}
	if reason := f.hub.SpaceRefreshError(f.next.Space); !strings.Contains(reason, "clock") {
		t.Fatalf("status says %q", reason)
	}
	f.inUse(t, f.mapBefore)
}

func (f *aheadFixture) inUse(t *testing.T, m pairbook.SignedSpaceMap) {
	t.Helper()
	v, _ := f.hub.SpaceAuthority(m.Space)
	messageSyncEqual(t, v.Mark, m.Mark())
}

// waits checks that exactly these re-reads are due.
func (f *aheadFixture) waits(t *testing.T, want ...time.Duration) {
	t.Helper()
	messageSyncEqual(t, len(f.timers), len(want))
	for _, timer := range f.timers {
		messageSyncEqual(t, timer.wait, want[0])
	}
}

// due advances the clock by the one timer's wait and runs it.
func (f *aheadFixture) due(t *testing.T) {
	t.Helper()
	for id, timer := range f.timers {
		delete(f.timers, id)
		f.now = f.now.Add(timer.wait)
		timer.f()
	}
	messageSyncEqual(t, len(f.hub.refresher.kick), 0) // it needs no pass over every space
}

func TestAReReadThatFiresAfterStoppingDoesNothing(t *testing.T) {
	f := newAheadFixture(t, time.Minute)
	f.refused(t)
	f.hub.authority.mu.Lock()
	late := f.timers
	f.timers = map[int]rereadTimer{}
	f.hub.authority.mu.Unlock()
	f.now = f.now.Add(time.Minute)
	f.hub.authority.close()
	for _, timer := range late {
		timer.f()
	}
	mark, err := f.hub.store.SpaceMapMark(f.ctx, f.next.Space)
	messageWorkerOK(t, err)
	messageSyncEqual(t, mark, f.mapBefore.Mark())
}

func TestAMapDatedAheadIsReadAgainWhenItsTimeComes(t *testing.T) {
	f := newAheadFixture(t, 2*time.Minute)
	f.refused(t)
	f.waits(t, 2*time.Minute)
	f.now = f.now.Add(30 * time.Second)
	f.refused(t) // a pass meanwhile: still refused, still one timer
	f.waits(t, 90*time.Second)
	f.due(t)
	f.inUse(t, f.next)
	messageSyncEqual(t, f.hub.SpaceRefreshError(f.next.Space), "")
}

func TestTheReReadTakesWhatTheDirectoryHasThen(t *testing.T) {
	f := newAheadFixture(t, time.Minute)
	f.refused(t)
	f.serve(30 * time.Second)
	f.due(t)
	f.inUse(t, f.next)
}

func TestAMapDatedFarAheadEndsTheTimerOfTheOneItReplaces(t *testing.T) {
	f := newAheadFixture(t, 2*time.Second)
	f.refused(t)
	f.waits(t, 2*time.Second)
	f.serve(2 * refreshEvery)
	f.refused(t)
	f.waits(t)
}

func TestReReadsKeepADistanceAndLeaveFarDatesToThePasses(t *testing.T) {
	for ahead, want := range map[time.Duration][]time.Duration{
		time.Millisecond:                {rereadLeast},
		refreshEvery - time.Millisecond: {refreshEvery - time.Millisecond},
		refreshEvery:                    nil,
		24 * time.Hour:                  nil,
	} {
		f := newAheadFixture(t, ahead)
		f.refused(t)
		f.waits(t, want...)
	}
}

func TestNoReReadOnceItIsPointless(t *testing.T) {
	for name, end := range map[string]func(*aheadFixture) error{
		"the map came with a pass": func(f *aheadFixture) error {
			f.now = f.now.Add(time.Minute)
			err := f.hub.RefreshSpace(f.ctx, f.next.Space)
			for id, timer := range f.timers { // the new map's own expiry timer
				if timer.wait == time.Hour {
					delete(f.timers, id)
				}
			}
			return err
		},
		"the space was left": func(f *aheadFixture) error { return f.hub.unpinSpace(f.ctx, spaceKey(f.next.Space)) },
		"the hub stopped":    func(f *aheadFixture) error { f.hub.authority.close(); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			f := newAheadFixture(t, time.Minute)
			f.refused(t)
			messageWorkerOK(t, end(f))
			f.waits(t)
		})
	}
}

func TestAForgedMapDatedAheadStartsNoReRead(t *testing.T) {
	f := newAheadFixture(t, time.Minute)
	f.next.Sig[0] ^= 1
	if err := f.hub.RefreshSpace(f.ctx, f.next.Space); !errors.Is(err, pairbook.ErrInvalid) {
		t.Fatalf("a forged map: %v", err)
	}
	f.waits(t)
}

func TestARestartNamesTheClockForAMapDatedAhead(t *testing.T) {
	f := newPausedSpaceFixture(t, addressPeer(t))
	restart := func(at time.Time) string {
		var out bytes.Buffer
		h := New(f.hub.store, 0, slog.New(slog.NewTextHandler(&out, nil)))
		defer h.authority.close()
		clock := realSpaceTiming()
		clock.Now = func() time.Time { return at }
		h.SetSpaceTiming(clock)
		h.restoreSpaceMaps(f.ctx)
		return out.String()
	}
	issued, expires := time.UnixMilli(f.mapBefore.IssuedAt), time.UnixMilli(f.mapBefore.ExpiresAt)
	if out := restart(issued.Add(-time.Second)); !strings.Contains(out, "clock") {
		t.Errorf("a clock set back says %q", out)
	}
	if out := restart(expires); strings.Contains(out, "space map not restored") {
		t.Errorf("an expired map says %q", out)
	}
}
