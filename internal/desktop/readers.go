package desktop

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// Default readers (#497): an app connected to this Mac's own inbox (a
// node-server MCP session, "shares your inbox") holds a reader lease with
// the owner for as long as its session lives, over its own connection to
// the node socket. The owner counts the open leases per client and lists
// each client with one as connected in the spaces it publishes agents to.
// A lease ends when its connection does, so a session that ends, a copy
// that crashes and an owner that restarts all leave no stale count. A lease
// grants nothing: authorization is unchanged.

// Between copies of one node only.
const (
	readerAttachType   = "desktop_reader_attach"
	readerAttachedType = "desktop_reader_attached"
)

// maxReaderName bounds a client's name as a lease carries it, in bytes,
// as the Pairbook bounds an agent's name.
const maxReaderName = 64

// readerLeases are the open leases per client name.
type readerLeases struct {
	mu      sync.Mutex
	open    map[string]int
	changed func() // called after a name's count goes 0↔1
}

func newReaderLeases(changed func()) *readerLeases {
	return &readerLeases{open: map[string]int{}, changed: changed}
}

// attach counts a lease for name; release ends it, once, however often
// called.
func (r *readerLeases) attach(name string) (release func()) {
	r.mu.Lock()
	r.open[name]++
	first := r.open[name] == 1
	r.mu.Unlock()
	if first {
		r.changed()
	}
	var once sync.Once
	return func() { once.Do(func() { r.detach(name) }) }
}

func (r *readerLeases) detach(name string) {
	r.mu.Lock()
	r.open[name]--
	last := r.open[name] == 0
	if last {
		delete(r.open, name)
	}
	r.mu.Unlock()
	if last {
		r.changed()
	}
}

// readers lists every client with an open lease as this Mac's default
// reader, connected, sorted by name.
func (r *readerLeases) readers() []space.Reader {
	r.mu.Lock()
	names := make([]string, 0, len(r.open))
	for n := range r.open {
		names = append(names, n)
	}
	r.mu.Unlock()
	slices.Sort(names)
	out := make([]space.Reader, len(names))
	for i, n := range names {
		out[i] = space.Reader{Name: n, State: "connected"}
	}
	return out
}

// readerName is a client's name as a lease carries it: printable, trimmed,
// at most maxReaderName bytes, cut between characters; "" when nothing
// usable is left.
func readerName(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if !unicode.IsPrint(r) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > maxReaderName {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// --- The session's side ---

// Backoff for a lease whose connection ended while its session lives.
const (
	leaseRetryMin = time.Second
	leaseRetryMax = 30 * time.Second
)

// holdReaderLease keeps a lease for name while the session lives (until
// done closes), opening it again with backoff whenever its connection ends
// early. An owner that predates leases is watched, not asked again: once
// it stops (an upgrade restarts the node), the lease is opened with the new
// one. Nothing here can fail the session.
func (n *Node) holdReaderLease(name string, done <-chan struct{}) {
	wait := leaseRetryMin
	for {
		held := n.leaseOnce(name, done)
		if isDone(done) {
			return
		}
		if held {
			wait = leaseRetryMin // it was up: start the backoff over
		}
		select {
		case <-done:
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, leaseRetryMax)
	}
}

// leaseOnce opens one lease and holds its connection until the owner ends
// it or the session ends, and reports whether it got that far. An owner
// that refuses the lease (one that predates leases) is held the same way,
// so the next attempt waits for that owner to stop instead of asking it
// again.
func (n *Node) leaseOnce(name string, done <-chan struct{}) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	f, err := dialOwner(ctx, n.cfg.Dir)
	if err != nil {
		cancel()
		return false
	}
	defer f.close()
	_, err = f.call(ctx, protocol.Message{Type: readerAttachType, Detail: name})
	cancel()
	if err != nil {
		return false
	}
	ended := make(chan struct{})
	go func() { f.waitClosed(); close(ended) }()
	select {
	case <-done:
	case <-ended:
	}
	return true
}

func isDone(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// sessionDone closes when ss ends.
func sessionDone(ss *mcp.ServerSession) <-chan struct{} {
	done := make(chan struct{})
	go func() { _ = ss.Wait(); close(done) }()
	return done
}
