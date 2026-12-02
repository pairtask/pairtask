package desktop

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/store"
)

// loopbackOnly is a machine whose one address is 127.0.0.1.
func loopbackOnly() ([]net.Addr, error) {
	return []net.Addr{&net.IPNet{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)}}, nil
}

type listenerUnderTest struct {
	*inviteListener
	destinations atomic.Pointer[[]string]
	off          atomic.Bool
	served       chan string
}

func newListenerUnderTest(t *testing.T) *listenerUnderTest {
	t.Helper()
	u := &listenerUnderTest{served: make(chan string, 4)}
	none := []string{}
	u.destinations.Store(&none)
	u.inviteListener = &inviteListener{
		read: func(context.Context, time.Time) (store.InviteListening, error) {
			return store.InviteListening{Destinations: *u.destinations.Load()}, nil
		},
		off:    u.off.Load,
		listen: listenHere(loopbackOnly),
		log:    slog.New(slog.DiscardHandler),
		binds:  map[string]*inviteBind{},
		serve: func(_ context.Context, c net.Conn, destination string, _ *store.InviteListening) {
			u.served <- destination
			c.Close()
		},
	}
	t.Cleanup(func() { u.closeAll(); u.wg.Wait() })
	return u
}

func (u *listenerUnderTest) want(d ...string) { u.destinations.Store(&d) }

// addr is the address destination's listener is bound to.
func (u *listenerUnderTest) addr(t *testing.T, destination string) string {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	b := u.binds[destination]
	if b == nil {
		t.Fatalf("not listening at %s", destination)
	}
	return b.ln.Addr().String()
}

// listensAt reconciles and checks the addresses listened at.
func (u *listenerUnderTest) listensAt(t *testing.T, want ...string) {
	t.Helper()
	u.reconcile(context.Background())
	if got := u.listening(); !slices.Equal(got, want) {
		t.Fatalf("listening at %v, want %v", got, want)
	}
}

// closed checks nothing answers at addr.
func closed(t *testing.T, addr string) {
	t.Helper()
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Fatalf("the port at %s is still open", addr)
	}
}

func TestInviteListenerListensOnlyWhileOnAndAnInviteWantsIt(t *testing.T) {
	u := newListenerUnderTest(t)
	u.listensAt(t)
	const here = "127.0.0.1:0"
	u.want(here)
	u.listensAt(t, here)
	addr := u.addr(t, here)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if got := <-u.served; got != here {
		t.Fatalf("served as %q, want the invite's address", got)
	}
	u.off.Store(true)
	u.listensAt(t)
	closed(t, addr)
	u.off.Store(false)
	u.listensAt(t, here)
	u.want()
	u.listensAt(t)
}

func TestInviteListenerBindsOnlyAnAddressOfThisMachine(t *testing.T) {
	listen := listenHere(loopbackOnly)
	for _, d := range []string{"0.0.0.0:0", "[::]:0", "10.9.9.9:0"} {
		if ln, err := listen(d); err == nil {
			ln.Close()
			t.Fatalf("listened at %s", d)
		} else if !errors.Is(err, errNotHere) {
			t.Fatalf("%s: %v, want errNotHere", d, err)
		}
	}
	ln, err := listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if host, _, _ := net.SplitHostPort(ln.Addr().String()); host != "127.0.0.1" {
		t.Fatalf("bound %s, want only the invite's own address", ln.Addr())
	}
}

func TestInviteListenerClosesEverythingWhenTheBrokerStops(t *testing.T) {
	u := newListenerUnderTest(t)
	u.want("127.0.0.1:0")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { u.run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(u.listening()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	addr := u.addr(t, "127.0.0.1:0")
	cancel()
	<-done
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Fatal("the port stayed open after the broker stopped")
	}
}

func TestInviteListenerRefusesANewInviteAtABusyPort(t *testing.T) {
	u := newListenerUnderTest(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	if err := u.canListen(taken.Addr().String()); err == nil {
		t.Fatal("a busy port was accepted for a new invite")
	}
	if err := u.canListen("10.9.9.9:7446"); !errors.Is(err, errNotHere) {
		t.Fatalf("another machine's address: %v", err)
	}
	const here = "127.0.0.1:0"
	u.want(here)
	u.reconcile(context.Background())
	if err := u.canListen(here); err != nil {
		t.Fatalf("an address already listened at: %v", err)
	}
}

func TestInviteListenerMakesNoInviteAndBindsNothingWhileOff(t *testing.T) {
	u := newListenerUnderTest(t)
	bound := 0
	listen := u.listen
	u.listen = func(d string) (net.Listener, error) { bound++; return listen(d) }
	u.off.Store(true)
	if err := u.canListen("127.0.0.1:0"); !errors.Is(err, errOffNoInvites) {
		t.Fatalf("Off: %v", err)
	}
	if bound != 0 {
		t.Fatal("a port was bound while Off")
	}
}
