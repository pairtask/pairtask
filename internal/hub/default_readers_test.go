package hub

import (
	"context"
	"crypto"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// A default reader is never listed as a shared agent: it travels apart,
// so neither a client nor an older Pairbook can take it for one (codex-1).
func TestDefaultReadersStayApartFromSharedAgents(t *testing.T) {
	h := newTestHub(t)
	ctx := context.Background()
	reader := space.Reader{Name: "Claude Desktop", State: "connected"}
	readers := []space.Reader{reader}
	h.SetDefaultReaders(func() []space.Reader { return readers })
	agents, err := h.listedAgents(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	if len(agents) != 0 {
		t.Fatalf("the reader is listed as a shared agent: %+v", agents)
	}
	if got := h.defaultReaders(); len(got) != 1 || got[0] != reader {
		t.Fatalf("readers %+v, want the reader", got)
	}
	readers = nil
	if got := h.defaultReaders(); len(got) != 0 {
		t.Fatalf("readers %+v after the last session ended", got)
	}
	h.SetDefaultReaders(nil)
	if got := h.defaultReaders(); got != nil {
		t.Fatalf("no source, readers %+v", got)
	}
}

// The status view carries a workspace's readers in their own field.
func TestWorkspaceViewKeepsReadersApart(t *testing.T) {
	v := workspaceView(space.WorkspaceStatus{Workspace: "w",
		Agents:  []space.Agent{{Name: "codex-1"}},
		Readers: []space.Reader{{Name: "Claude Desktop", State: "connected"}}})
	if len(v.Agents) != 1 || v.Agents[0].Name != "codex-1" {
		t.Fatalf("agents %+v", v.Agents)
	}
	if len(v.Readers) != 1 {
		t.Fatalf("readers %+v, want one", v.Readers)
	}
	if want := (protocol.SpaceReader{Name: "Claude Desktop", State: "connected"}); v.Readers[0] != want {
		t.Fatalf("reader %+v, want %+v", v.Readers[0], want)
	}
}

type readerPublication struct {
	readers []space.Reader
	finish  chan struct{}
}

type slowReaderDirectory struct {
	space.MapDirectory
	space.Statuser
	started chan readerPublication
	written chan []space.Reader
	done    <-chan struct{}
}

func (d slowReaderDirectory) PublishAgents(_ context.Context, _ space.Pin, _ []space.Agent, readers []space.Reader) error {
	call := readerPublication{readers: readers, finish: make(chan struct{})}
	select {
	case d.started <- call:
	case <-d.done:
		return context.Canceled
	}
	select {
	case <-call.finish:
		d.written <- readers
		return nil
	case <-d.done:
		return context.Canceled
	}
}

// A slow publish that still lists a reader can't land after the newer one
// that retracts it (fixture by codex-1): publishes run one at a time, and
// each reads the readers only once it runs.
func TestDefaultReaderRetractionCannotBeOverwrittenByAnEarlierPublish(t *testing.T) {
	r := newReaderRace(t)
	r.hub.DefaultReadersChanged()
	attach := r.awaitPublish()
	if len(attach.readers) != 1 {
		t.Fatal("first publish did not contain the attached reader")
	}
	r.connected.Store(false)
	r.hub.DefaultReadersChanged()
	if last := r.lastWritten(attach); len(last) != 0 {
		t.Fatalf("directory falsely lists a reader after its final lease ended: %+v", last)
	}
}

// readerRace is a hub publishing to a directory that holds each publish
// until the test lets it land.
type readerRace struct {
	t         *testing.T
	ctx       context.Context
	hub       *Hub
	directory slowReaderDirectory
	connected atomic.Bool
}

func newReaderRace(t *testing.T) *readerRace {
	t.Helper()
	low, _ := newDialOrderPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	r := &readerRace{t: t, ctx: ctx, hub: low.dialer.h, directory: slowReaderDirectory{
		started: make(chan readerPublication, 2),
		written: make(chan []space.Reader, 2), done: ctx.Done(),
	}}
	r.connected.Store(true)
	r.hub.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		return r.directory, nil
	}})
	r.hub.SetDefaultReaders(r.readers)
	return r
}

func (r *readerRace) readers() []space.Reader {
	if r.connected.Load() {
		return []space.Reader{{Name: "Cursor", State: "connected"}}
	}
	return nil
}

func (r *readerRace) awaitPublish() readerPublication {
	r.t.Helper()
	select {
	case publish := <-r.directory.started:
		return publish
	case <-r.ctx.Done():
		r.t.Fatal("no publication")
		return readerPublication{}
	}
}

// commit lets publish land and answers what it wrote.
func (r *readerRace) commit(publish readerPublication) []space.Reader {
	r.t.Helper()
	close(publish.finish)
	select {
	case readers := <-r.directory.written:
		return readers
	case <-r.ctx.Done():
		r.t.Fatal("publication never reached the directory")
		return nil
	}
}

// lastWritten lets the held attach and the retraction land, in whatever
// order the hub allows, and answers what landed last.
func (r *readerRace) lastWritten(attach readerPublication) []space.Reader {
	r.t.Helper()
	select {
	case detach := <-r.directory.started:
		if got := r.commit(detach); len(got) != 0 {
			r.t.Fatal("detach did not retract the reader")
		}
		return r.commit(attach)
	case <-time.After(2 * readersSettle):
		r.commit(attach)
		return r.commit(r.awaitPublish())
	}
}

type slowRoster struct {
	space.MapDirectory
	space.Statuser
	started chan struct{}
	release chan struct{}
}

func (d slowRoster) PublishAgents(ctx context.Context, pin space.Pin, _ []space.Agent, _ []space.Reader) error {
	if pin.Space != "slow" {
		return nil
	}
	close(d.started)
	select {
	case <-d.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A slow Pairbook delays only its own space's publishes (fixture by
// codex-1): another space's goes out at once.
func TestDefaultReadersSlowSpaceDoesNotBlockAnother(t *testing.T) {
	low, _ := newDialOrderPair(t)
	h := low.dialer.h
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	directory := slowRoster{started: make(chan struct{}), release: make(chan struct{})}
	defer close(directory.release)
	h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		return directory, nil
	}})
	go h.publishAgents(ctx, space.Pin{Space: "slow", Base: "https://slow.invalid"})
	select {
	case <-directory.started:
	case <-ctx.Done():
		t.Fatal("first publish did not start")
	}
	healthy := make(chan error, 1)
	go func() { healthy <- h.publishAgents(ctx, space.Pin{Space: "healthy", Base: "https://healthy.invalid"}) }()
	select {
	case err := <-healthy:
		messageWorkerOK(t, err)
	case <-time.After(time.Second):
		t.Fatal("a different Pairbook's slow publication blocked the healthy space")
	}
}

// countingRoster counts agents publishes and answers every status call.
type countingRoster struct {
	space.MapDirectory
	published *atomic.Int32
}

func (countingRoster) Heartbeat(context.Context, space.Pin) error { return nil }
func (countingRoster) Status(context.Context, space.Pin) ([]space.PersonStatus, error) {
	return nil, nil
}
func (r countingRoster) PublishAgents(context.Context, space.Pin, []space.Agent, []space.Reader) error {
	r.published.Add(1)
	return nil
}

// A quiet machine sends its agents again every agentsRepublish from its
// heartbeat, so a Pairbook never counts its list stale; within that time
// heartbeats send nothing new (the home Mac's audit, 2026-12-04).
func TestAgentsAreSentAgainBeforeAPairbookCountsThemStale(t *testing.T) {
	low, _ := newDialOrderPair(t)
	h := low.dialer.h
	now := time.Now()
	timing := realSpaceTiming()
	timing.Now = func() time.Time { return now }
	h.SetSpaceTiming(timing)
	var published atomic.Int32
	h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		return countingRoster{published: &published}, nil
	}})
	ctx := context.Background()
	h.presencePass(ctx)
	if got := published.Load(); got != 1 {
		t.Fatalf("first heartbeat sent %d agent lists, want 1", got)
	}
	backdate := func(by time.Duration) { // the map outlives no 12 h here: move the last publish instead
		h.readers.published.Range(func(k, _ any) bool { h.readers.published.Store(k, now.Add(-by)); return true })
	}
	backdate(agentsRepublish - time.Minute)
	h.presencePass(ctx)
	if got := published.Load(); got != 1 {
		t.Fatalf("a heartbeat within %v sent the list again (%d)", agentsRepublish, got)
	}
	backdate(agentsRepublish)
	h.presencePass(ctx)
	if got := published.Load(); got != 2 {
		t.Fatalf("after %v the list wasn't sent again (%d)", agentsRepublish, got)
	}
}
