package desktop

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pairtask/pairtask/internal/store"
)

// The invite listener (#494, designs/invites/listener.md): Claude Desktop
// listens on nothing, except while it is On and an invite of its is valid.
// Then it listens at each valid invite's address, only on an interface of
// this machine and never on every interface, and serves there only joins
// through those invites and the settlement of machines that joined through
// one, until 15 minutes after their decision reached them. When the last
// invite and settlement end, or the node is turned Off, it closes.

// invitePoll is how often the listener reads what it should serve: an
// invite's expiry, a decision's grace and the Off switch take effect
// within it.
const invitePoll = 2 * time.Second

// inviteConns bounds the connections one invite address serves at once;
// the pairing server's handshake and pairing bounds apply within it.
const inviteConns = 16

// errNotHere: an invite's address isn't one of this machine's.
var errNotHere = errors.New("not an address of this machine")

// errOffNoInvites: while Off this Mac listens on nothing, so it makes no
// invite either, and never binds a port to check one.
var errOffNoInvites = errors.New("Pairtask is Off on this Mac; turn it On to invite")

// inviteListener keeps the invite addresses' listeners as the store says.
type inviteListener struct {
	read   func(ctx context.Context, now time.Time) (store.InviteListening, error)
	off    func() bool
	serve  func(ctx context.Context, c net.Conn, destination string, admit *store.InviteListening)
	listen func(destination string) (net.Listener, error)
	log    *slog.Logger

	now   atomic.Pointer[store.InviteListening]
	mu    sync.Mutex
	binds map[string]*inviteBind
	wg    sync.WaitGroup
}

// inviteBind is one address's listener.
type inviteBind struct {
	ln     net.Listener
	cancel context.CancelFunc
}

// run reconciles until ctx ends, then closes every listener.
func (l *inviteListener) run(ctx context.Context) {
	t := time.NewTicker(invitePoll)
	defer t.Stop()
	for {
		l.reconcile(ctx)
		select {
		case <-ctx.Done():
			l.closeAll()
			l.wg.Wait()
			return
		case <-t.C:
		}
	}
}

// reconcile opens the addresses now wanted and closes the others.
func (l *inviteListener) reconcile(ctx context.Context) {
	want := l.wanted(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeOthers(want)
	l.openMissing(ctx, want)
}

// closeOthers closes the listeners at addresses not wanted; mu held.
func (l *inviteListener) closeOthers(want []string) {
	for d, b := range l.binds {
		if slices.Contains(want, d) {
			continue
		}
		b.close()
		delete(l.binds, d)
	}
}

// openMissing listens at the wanted addresses not yet listened at; mu held.
func (l *inviteListener) openMissing(ctx context.Context, want []string) {
	for _, d := range want {
		if l.binds[d] == nil {
			l.open(ctx, d)
		}
	}
}

// wanted is the addresses to listen at now: none while Off, or when the
// store can't be read.
func (l *inviteListener) wanted(ctx context.Context) []string {
	if l.off() {
		return nil
	}
	now, err := l.read(ctx, time.Now())
	if err != nil {
		l.log.Warn("invite listener: can't read the invites", "error", err)
		return nil
	}
	l.now.Store(&now)
	return now.Destinations
}

// open listens at destination; an address that isn't this machine's, or a
// busy port, is logged and tried again on the next poll.
func (l *inviteListener) open(ctx context.Context, destination string) {
	ln, err := l.listen(destination)
	if err != nil {
		l.log.Warn("invite listener: can't listen", "destination", destination, "error", err)
		return
	}
	bctx, cancel := context.WithCancel(ctx)
	l.binds[destination] = &inviteBind{ln: ln, cancel: cancel}
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		l.accept(bctx, ln, destination)
	}()
}

// accept serves the address's connections, at most inviteConns at once.
func (l *inviteListener) accept(ctx context.Context, ln net.Listener, destination string) {
	slots := make(chan struct{}, inviteConns)
	var conns sync.WaitGroup
	defer conns.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		conns.Add(1)
		go func() {
			defer conns.Done()
			defer func() { <-slots }()
			l.serveOne(ctx, c, destination)
		}()
	}
}

// serveOne serves c under what the store said last, closing it with ctx.
func (l *inviteListener) serveOne(ctx context.Context, c net.Conn, destination string) {
	admit := l.now.Load()
	if admit == nil {
		c.Close()
		return
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	l.serve(ctx, c, destination, admit)
}

func (b *inviteBind) close() {
	b.cancel()
	b.ln.Close()
}

func (l *inviteListener) closeAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for d, b := range l.binds {
		b.close()
		delete(l.binds, d)
	}
}

// canListen checks that a new invite's address can be listened at: never
// while Off; one already listened at can; else it is bound and closed again.
func (l *inviteListener) canListen(destination string) error {
	if l.off() {
		return errOffNoInvites
	}
	l.mu.Lock()
	_, bound := l.binds[destination]
	l.mu.Unlock()
	if bound {
		return nil
	}
	ln, err := l.listen(destination)
	if err != nil {
		return err
	}
	return ln.Close()
}

// listening is the addresses listened at now.
func (l *inviteListener) listening() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, 0, len(l.binds))
	for d := range l.binds {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

// listenHere listens at destination only when its host is an address of
// this machine, never an unspecified one: a name is resolved, and only
// this machine's addresses among its answers are used.
func listenHere(addrs func() ([]net.Addr, error)) func(destination string) (net.Listener, error) {
	return func(destination string) (net.Listener, error) {
		host, port, err := net.SplitHostPort(destination)
		if err != nil {
			return nil, err
		}
		ip, err := ownAddress(host, addrs)
		if err != nil {
			return nil, err
		}
		return net.Listen("tcp", net.JoinHostPort(ip.String(), port))
	}
}

// ownAddress is host's address that is one of this machine's.
func ownAddress(host string, addrs func() ([]net.Addr, error)) (net.IP, error) {
	candidates, err := resolve(host)
	if err != nil {
		return nil, err
	}
	mine, err := addrs()
	if err != nil {
		return nil, err
	}
	for _, ip := range candidates {
		if bindable(ip) && hasIP(mine, ip) {
			return ip, nil
		}
	}
	return nil, errNotHere
}

// resolve is host's addresses: itself when it is one.
func resolve(host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// bindable: one address, not every interface's or a group's.
func bindable(ip net.IP) bool { return !ip.IsUnspecified() && !ip.IsMulticast() }

func hasIP(addrs []net.Addr, ip net.IP) bool {
	return slices.ContainsFunc(addrs, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.Equal(ip)
	})
}
