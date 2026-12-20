package bridge

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// quickRedial shortens the waits between redials for one test.
func quickRedial(t *testing.T, first time.Duration) {
	t.Helper()
	oldFirst, oldMost := redialFirst, redialMost
	redialFirst, redialMost = first, 4*first
	t.Cleanup(func() { redialFirst, redialMost = oldFirst, oldMost })
}

// dialGate counts a client's registrations and can hold them back, so a
// test can make the broker accept something while the listener is away.
type dialGate struct {
	mu        sync.Mutex
	held      chan struct{}
	attempts  int
	connected int
}

func gateDials(c *LazyClient) *dialGate {
	g := &dialGate{}
	dial := c.dial
	c.dial = func(ctx context.Context) (*Client, error) {
		g.mu.Lock()
		g.attempts++
		held := g.held
		g.mu.Unlock()
		if held != nil {
			select {
			case <-held:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		client, err := dial(ctx)
		if err == nil {
			g.mu.Lock()
			g.connected++
			g.mu.Unlock()
		}
		return client, err
	}
	return g
}

func (g *dialGate) hold() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held = make(chan struct{})
}

func (g *dialGate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.held)
	g.held = nil
}

func (g *dialGate) counts() (attempts, connected int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.attempts, g.connected
}

// redialingListener is a Desktop-style listener for agent at socket.
func redialingListener(t *testing.T, socket, agent string, host Publisher) (*Listener, *dialGate) {
	t.Helper()
	c, err := NewRedialingClient(ClientConfig{SocketPath: socket, AgentID: agent, Harness: "test"})
	requireNoError(t, err)
	g := gateDials(c)
	l := NewListener(context.Background(), c, host)
	t.Cleanup(l.Close)
	_, err = l.Activate(context.Background())
	requireNoError(t, err)
	return l, g
}

func awaitListenerState(t *testing.T, l *Listener, state string) ListenerStatus {
	t.Helper()
	deadline := time.Now().Add(crashBrokerStartup)
	for {
		status := l.Status()
		if status.State == state {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("listener state %q (%s), want %q", status.State, status.Error, state)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// awaitPublishedUntil collects what the host is given up to and including
// the message with ID last.
func awaitPublishedUntil(t *testing.T, p *testPublisher, last string) []protocol.Message {
	t.Helper()
	var out []protocol.Message
	for {
		select {
		case msg := <-p.messages:
			out = append(out, msg)
			if msg.MessageID == last {
				return out
			}
		case <-time.After(crashBrokerStartup):
			t.Fatalf("host never given %q; got %v", last, out)
			return nil
		}
	}
}

// restartRig is a redialing listener over a crash broker that a test
// restarts under it.
type restartRig struct {
	l      *Listener
	gate   *dialGate
	host   *testPublisher
	socket string
	stop   func()
}

// restart stops the broker under the listener, has a message with ID
// during accepted while it is away, then lets it back: the host gets the
// gap notice first and then only that message. It answers the new session.
func (r *restartRig) restart(t *testing.T, during string) string {
	t.Helper()
	r.gate.hold()
	r.stop()
	awaitListenerState(t, r.l, "reconnecting")
	r.stop = startCrashBroker(t, r.socket)
	sender := connectAgent(t, r.socket, "sender")
	sendTracked(t, sender, SendRequest{To: "desk", Text: "sent in the gap", MessageID: during})
	assertStage(t, nextFrame(t, sender), during, protocol.StageAccepted)
	r.gate.release()
	got := awaitPublishedUntil(t, r.host, during)
	assertEqual(t, "the gap notice comes first", got[0].Code, CodeListenerGap)
	assertEqual(t, "the notice is no one's message", got[0].From, "")
	assertEqual(t, "nothing given twice", len(got), 2)
	return awaitListenerState(t, r.l, "listening_delivery_unconfirmed").SessionID
}

// heldOnce: the fallback copy holds each of ids at most once.
func heldOnce(t *testing.T, l *Listener, ids ...string) {
	t.Helper()
	inbox, err := l.Receive(context.Background(), 100, 0)
	requireNoError(t, err)
	seen := map[string]int{}
	for _, msg := range inbox.Messages {
		seen[msg.MessageID]++
	}
	for _, id := range ids {
		assertEqual(t, "copies of "+id, seen[id] <= 1, true)
	}
}

func TestRedialingListenerComesBackAfterEachBrokerRestart(t *testing.T) {
	quickRedial(t, 20*time.Millisecond)
	socket := crashSocket(t)
	stop := startCrashBroker(t, socket)
	p := &testPublisher{messages: make(chan protocol.Message, 32)}
	l, gate := redialingListener(t, socket, "desk", p)
	sender := connectAgent(t, socket, "sender")
	sendTracked(t, sender, SendRequest{To: "desk", Text: "from before", MessageID: "before"})
	assertEqual(t, "first delivery", awaitPublished(t, p).MessageID, "before")
	rig := &restartRig{l: l, gate: gate, host: p, socket: socket, stop: stop}
	sessions := map[string]bool{l.Status().SessionID: true}
	for _, during := range []string{"during-1", "during-2"} {
		session := rig.restart(t, during)
		assertEqual(t, "a fresh session", sessions[session], false)
		sessions[session] = true
	}
	// The session's tools work without a restart, and acknowledge what
	// came before and during the gaps.
	ids := []string{"before", "during-1", "during-2"}
	for _, id := range ids {
		requireNoError(t, l.Acknowledge(context.Background(), id))
	}
	heldOnce(t, l, ids...)
}

func TestRedialingListenerStopsForAnotherOwner(t *testing.T) {
	quickRedial(t, 20*time.Millisecond)
	socket := crashSocket(t)
	stop := startCrashBroker(t, socket)
	p := &testPublisher{messages: make(chan protocol.Message, 8)}
	l, gate := redialingListener(t, socket, "desk", p)
	gate.hold()
	stop()
	awaitListenerState(t, l, "reconnecting")
	startCrashBroker(t, socket)
	owner := connectAgent(t, socket, "desk")
	gate.release()
	status := awaitListenerState(t, l, "disconnected")
	assertEqual(t, "refused as a duplicate", strings.Contains(status.Error, protocol.ErrDuplicateID), true)
	attempts, _ := gate.counts()
	time.Sleep(10 * redialFirst)
	after, _ := gate.counts()
	assertEqual(t, "no retry after a refusal", after, attempts)
	sender := connectAgent(t, socket, "sender")
	requireNoError(t, sender.Send(context.Background(), "desk", "still yours"))
	assertEqual(t, "the owner keeps its inbox", nextFrame(t, owner).From, "sender")
}

func TestRedialingListenerSharesAToolsRedial(t *testing.T) {
	quickRedial(t, 300*time.Millisecond)
	socket := crashSocket(t)
	stop := startCrashBroker(t, socket)
	p := &testPublisher{messages: make(chan protocol.Message, 8)}
	l, gate := redialingListener(t, socket, "desk", p)
	stop()
	awaitListenerState(t, l, "reconnecting")
	_, before := gate.counts()
	startCrashBroker(t, socket)
	// A tool call while the listener waits registers the session again.
	ctx := context.Background()
	if _, err := l.LazyClient.ReadStatus(ctx, ""); err != nil {
		// It found the broken connection first: that call shows the gap.
		_, err = l.LazyClient.ReadStatus(ctx, "")
		requireNoError(t, err)
	}
	awaitListenerState(t, l, "listening_delivery_unconfirmed")
	assertEqual(t, "the gap notice", awaitPublished(t, p).Code, CodeListenerGap)
	_, after := gate.counts()
	assertEqual(t, "one registration serves the tool and the listener", after-before, 1)
	sender := connectAgent(t, socket, "sender")
	requireNoError(t, sender.Send(ctx, "desk", "after the gap"))
	assertEqual(t, "delivered on the shared connection", awaitPublished(t, p).From, "sender")
}

func TestRedialingListenerClosesDuringAStalledWelcome(t *testing.T) {
	quickRedial(t, 20*time.Millisecond)
	socket := crashSocket(t)
	stop := startCrashBroker(t, socket)
	l, _ := redialingListener(t, socket, "desk", &testPublisher{messages: make(chan protocol.Message, 8)})
	stop()
	awaitListenerState(t, l, "reconnecting")
	// Something listens at the socket and never answers the hello.
	stalled, err := net.Listen("unix", socket)
	requireNoError(t, err)
	t.Cleanup(func() { stalled.Close() })
	accepted := make(chan net.Conn, 1)
	go func() {
		if conn, err := stalled.Accept(); err == nil {
			accepted <- conn
		}
	}()
	select {
	case conn := <-accepted:
		t.Cleanup(func() { conn.Close() })
	case <-time.After(crashBrokerStartup):
		t.Fatal("the listener never dialed again")
	}
	start := time.Now()
	l.Close()
	if took := time.Since(start); took > time.Second {
		t.Fatalf("Close took %s during a stalled welcome", took)
	}
	assertEqual(t, "stopped", l.Status().State, "stopped")
}

func TestPlainListenerStillNeedsARestart(t *testing.T) {
	quickRedial(t, 20*time.Millisecond)
	path, stop := startBroker(t)
	l := NewListener(context.Background(), lazyAgent(t, path, "worker"), &testPublisher{messages: make(chan protocol.Message, 8)})
	t.Cleanup(l.Close)
	_, err := l.Activate(context.Background())
	requireNoError(t, err)
	stop()
	status := awaitListenerState(t, l, "disconnected")
	assertEqual(t, "says to restart", strings.Contains(status.Error, "restart required"), true)
	time.Sleep(10 * redialFirst)
	assertEqual(t, "no redial", l.Status().State, "disconnected")
}

// heldPublisher holds the host's submission of a DND summary until it is
// let go, as a slow host would, then takes it; everything else passes on.
type heldPublisher struct {
	testPublisher
	summary chan struct{}         // closed once the summary waits
	let     chan struct{}         // closed to let it go
	held    chan protocol.Message // the summary, once taken
	once    sync.Once
	letOnce sync.Once
}

func (p *heldPublisher) Publish(ctx context.Context, msg protocol.Message) error {
	if msg.Type != protocol.TypeAttentionSummary {
		return p.testPublisher.Publish(ctx, msg)
	}
	p.once.Do(func() { close(p.summary) })
	<-p.let
	select {
	case p.held <- msg:
	default:
	}
	return nil
}

func (p *heldPublisher) release() { p.letOnce.Do(func() { close(p.let) }) }

// within waits for ready, or fails the test after the crash broker's
// startup allowance.
func within(t *testing.T, ready <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ready:
	case <-time.After(crashBrokerStartup):
		t.Fatalf("%s took over %s", what, crashBrokerStartup)
	}
}

// The broker goes away while the host is shown a DND summary: its receipt
// must not go to a connection a tool opened since, and the lost connection
// is a gap to reconnect after, not the end of the listener.
func TestRedialingListenerSummaryReceiptAfterTheBrokerWent(t *testing.T) {
	quickRedial(t, 20*time.Millisecond)
	socket := crashSocket(t)
	stop := startCrashBroker(t, socket)
	p := &heldPublisher{testPublisher: testPublisher{messages: make(chan protocol.Message, 8)},
		summary: make(chan struct{}), let: make(chan struct{}), held: make(chan protocol.Message, 1)}
	l, _ := redialingListener(t, socket, "desk", p)
	t.Cleanup(p.release) // runs before l.Close, so a failed step never leaves Close waiting on the host
	l.LazyClient.gate <- struct{}{}
	old := l.LazyClient.client
	l.LazyClient.release()
	// The summary arrives as the broker sends one: read by the listener.
	summary := protocol.Message{Type: protocol.TypeAttentionSummary, AttentionSummary: &protocol.AttentionSummary{Generation: 7}}
	requireNoError(t, old.bufferMessage(summary))
	within(t, p.summary, "the host getting the summary")
	stop()
	within(t, old.readDone, "the old connection closing")
	startCrashBroker(t, socket)
	// A tool registers the session again while the host still holds it.
	_, err := l.LazyClient.ReadStatus(context.Background(), "")
	if err != nil {
		_, err = l.LazyClient.ReadStatus(context.Background(), "")
	}
	requireNoError(t, err)
	l.LazyClient.gate <- struct{}{}
	replacement := l.LazyClient.client
	l.LazyClient.release()
	p.release()
	select {
	case got := <-p.held:
		assertEqual(t, "the summary reached the host", got.Type, protocol.TypeAttentionSummary)
	case <-time.After(crashBrokerStartup):
		t.Fatal("the host never took the summary")
	}
	assertEqual(t, "the tool's connection is untouched", replacement.connectionError(), error(nil))
	// The listener's own reading saw the loss and comes back on its own.
	awaitListenerState(t, l, "listening_delivery_unconfirmed")
	select {
	case got := <-p.messages:
		assertEqual(t, "the gap notice", got.Code, CodeListenerGap)
	case <-time.After(crashBrokerStartup):
		t.Fatal("no gap notice")
	}
	// The receipt on the lost connection is a gap, which only a redialing
	// listener reads on from.
	var gap *connectionGap
	err = l.deliverFrom(old, []protocol.Message{summary})
	if !errors.As(err, &gap) {
		t.Fatalf("a receipt on the lost connection: %v, want a connection gap", err)
	}
}
