package hub

import (
	"sync"
	"time"
)

// workerGroup tracks background workers until shutdown. Admission closes
// before shutdown waits: a worker started from another worker, or from a
// pairing change that lands during shutdown, is refused rather than added
// to a WaitGroup already being waited on. The zero value is open.
type workerGroup struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	closed bool
}

// Go runs fn in its own goroutine, tracked, and reports true; once
// shutdown has begun it runs nothing and reports false, so the caller
// releases what it reserved for fn.
func (g *workerGroup) Go(fn func()) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		fn()
	}()
	return true
}

// Wait waits for the workers admitted so far, leaving admission open.
func (g *workerGroup) Wait() { g.wg.Wait() }

// closeAndWait closes admission, then waits for the admitted workers.
func (g *workerGroup) closeAndWait() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.wg.Wait()
}

// stopTicker stops a worker's own ticker, if it made one.
func stopTicker(t *time.Ticker) {
	if t != nil {
		t.Stop()
	}
}
