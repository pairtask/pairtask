package hub

import (
	"context"
	"crypto"
	"sync/atomic"
	"testing"
	"time"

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
	if len(v.Readers) != 1 || v.Readers[0].Name != "Claude Desktop" || v.Readers[0].State != "connected" {
		t.Fatalf("readers %+v", v.Readers)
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
	low, _ := newDialOrderPair(t)
	h := low.dialer.h
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	directory := slowReaderDirectory{
		started: make(chan readerPublication, 2),
		written: make(chan []space.Reader, 2), done: ctx.Done(),
	}
	h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		return directory, nil
	}})
	var connected atomic.Bool
	connected.Store(true)
	h.SetDefaultReaders(func() []space.Reader {
		if connected.Load() {
			return []space.Reader{{Name: "Cursor", State: "connected"}}
		}
		return nil
	})
	awaitPublish := func() readerPublication {
		select {
		case publish := <-directory.started:
			return publish
		case <-ctx.Done():
			t.Fatal("no publication")
			return readerPublication{}
		}
	}
	commit := func(publish readerPublication) []space.Reader {
		close(publish.finish)
		select {
		case agents := <-directory.written:
			return agents
		case <-ctx.Done():
			t.Fatal("publication never reached the directory")
			return nil
		}
	}

	h.DefaultReadersChanged()
	attach := awaitPublish()
	if len(attach.readers) != 1 {
		t.Fatal("first publish did not contain the attached reader")
	}
	connected.Store(false)
	h.DefaultReadersChanged()
	var last []space.Reader
	select {
	case detach := <-directory.started:
		if got := commit(detach); len(got) != 0 {
			t.Fatal("detach did not retract the reader")
		}
		last = commit(attach)
	case <-time.After(2 * readersSettle):
		commit(attach)
		last = commit(awaitPublish())
	}
	if len(last) != 0 {
		t.Fatalf("directory falsely lists a reader after its final lease ended: %+v", last)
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
