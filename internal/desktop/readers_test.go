package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// readerDir is a short data directory: socket paths have a length limit.
func readerDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "rd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func startReaderOwner(t *testing.T, dir string) *Node {
	t.Helper()
	n, err := Start(context.Background(), Config{Dir: dir, Name: "mac"})
	if err != nil {
		t.Fatal(err)
	}
	if !n.Owner() {
		t.Fatal("the first copy doesn't own the node")
	}
	return n
}

// readersListed are the default readers n's owner publishes now.
func readersListed(n *Node) []string {
	n.mu.Lock()
	own := n.own
	n.mu.Unlock()
	if own == nil || own.leases == nil {
		return nil
	}
	var names []string
	for _, a := range own.leases.readers() {
		if a.State != "connected" {
			return []string{"bad entry " + a.Name}
		}
		names = append(names, a.Name)
	}
	return names
}

func eventuallyListed(t *testing.T, n *Node, want ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if slices.Equal(readersListed(n), want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("listed %v, want %v", readersListed(n), want)
}

// Two sessions of one app are one reader; it stays connected until the
// last one ends, and changes are announced only at 0↔1.
func TestReaderLeasesCountPerName(t *testing.T) {
	changes := 0
	r := newReaderLeases(func() { changes++ })
	first := r.attach("Claude Desktop")
	second := r.attach("Claude Desktop")
	if got := r.readers(); len(got) != 1 || got[0].Name != "Claude Desktop" {
		t.Fatalf("agents %+v, want one Claude Desktop", got)
	}
	first()
	first() // a release counts once
	if got := r.readers(); len(got) != 1 {
		t.Fatalf("one session left, listed %+v", got)
	}
	second()
	if got := r.readers(); len(got) != 0 {
		t.Fatalf("no session left, listed %+v", got)
	}
	if changes != 2 {
		t.Fatalf("%d announcements, want 2 (0→1 and 1→0)", changes)
	}
}

// A lease ends with its connection: a session's copy that crashes leaves
// no reader behind.
func TestReaderLeaseEndsWithItsConnection(t *testing.T) {
	dir := readerDir(t)
	owner := startReaderOwner(t, dir)
	defer owner.Close()
	f, err := dialOwner(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.call(context.Background(), protocol.Message{Type: readerAttachType, Detail: "Cursor"})
	if err != nil || out.Type != readerAttachedType {
		t.Fatalf("attach: %+v %v", out, err)
	}
	eventuallyListed(t, owner, "Cursor")
	f.close() // as a crash closes it
	eventuallyListed(t, owner)
}

// A live session keeps its lease across an owner restart: the lease comes
// back once a new owner runs the node, and ends with the session.
func TestReaderLeaseComesBackAfterOwnerRestart(t *testing.T) {
	dir := readerDir(t)
	first := startReaderOwner(t, dir)
	client := &Node{cfg: Config{Dir: dir}}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() { client.holdReaderLease("Codex", done); close(stopped) }()
	eventuallyListed(t, first, "Codex")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second := startReaderOwner(t, dir)
	defer second.Close()
	eventuallyListed(t, second, "Codex")
	close(done) // the session ends
	eventuallyListed(t, second)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the lease kept going after its session ended")
	}
}

// An owner that predates leases answers with an error: the session goes on
// unlisted, the old owner is asked once and then only watched, and once it
// stops (an upgrade) the lease is opened with the new owner.
func TestReaderLeaseWaitsOutAnOlderOwner(t *testing.T) {
	dir := readerDir(t)
	sock, err := socketPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	asked := make(chan net.Conn, 8)
	go refuseLeases(ln, asked)
	client := &Node{cfg: Config{Dir: dir}}
	done := make(chan struct{})
	defer close(done)
	go client.holdReaderLease("Codex", done)
	var old net.Conn
	select {
	case old = <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("never asked")
	}
	time.Sleep(3 * leaseRetryMin)
	if len(asked) != 0 {
		t.Fatalf("asked the older owner again %d times", len(asked))
	}
	ln.Close() // the older owner stops
	old.Close()
	os.Remove(sock)
	owner := startReaderOwner(t, dir)
	defer owner.Close()
	eventuallyListed(t, owner, "Codex")
}

// refuseLeases answers every request as an owner that predates leases, and
// keeps the connection open as that owner does.
func refuseLeases(ln net.Listener, asked chan<- net.Conn) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if bufio.NewScanner(c).Scan() {
			b, _ := json.Marshal(protocol.Message{Type: protocol.TypeError, Code: "malformed_frame", Detail: "unknown type"})
			_, _ = c.Write(append(b, '\n'))
		}
		asked <- c
	}
}

// A client's name is kept printable and bounded.
func TestReaderName(t *testing.T) {
	long := strings.Repeat("a", 80)
	for in, want := range map[string]string{
		"  claude-ai ":          "claude-ai",
		"bad\x00name\nhere":     "badnamehere",
		long:                    long[:maxReaderName],
		strings.Repeat("é", 40): strings.Repeat("é", 32), // 64 bytes, cut between characters
		"\x01\x02":              "",
	} {
		if got := readerName(in); got != want {
			t.Errorf("readerName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A lease for a name with nothing usable in it is refused: the connection
// closes and nothing is listed.
func TestReaderLeaseRefusesAnEmptyName(t *testing.T) {
	dir := readerDir(t)
	owner := startReaderOwner(t, dir)
	defer owner.Close()
	f, err := dialOwner(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	if out, err := f.call(context.Background(), protocol.Message{Type: readerAttachType, Detail: " \x01 "}); err == nil {
		t.Fatalf("attached an empty name: %+v", out)
	}
	if got := readersListed(owner); len(got) != 0 {
		t.Fatalf("listed %v", got)
	}
}
