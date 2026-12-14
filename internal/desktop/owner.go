package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pairtask/pairtask/internal/buildinfo"
	"github.com/pairtask/pairtask/internal/hub"
	"github.com/pairtask/pairtask/internal/peer/pake"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/server"
	"github.com/pairtask/pairtask/internal/store"
)

// SocketFile is where the owning copy shares its broker, in the data
// directory: one JSON operator request per line, then its answer.
const SocketFile = "node.sock"

// maxLine bounds one request or answer on the socket.
const maxLine = 1 << 20

// ErrSocketPathTooLong: the data directory's path leaves no room for the
// socket's, so its owner can't share the node.
var ErrSocketPathTooLong = errors.New("the data folder's path is too long to share the node between Claude surfaces: pass a shorter --dir")

// maxSocketPath is the longest socket path the system binds: sun_path
// less its terminating NUL.
func maxSocketPath() int {
	if runtime.GOOS == "darwin" {
		return 103
	}
	return 107
}

// socketPath is where dir's owner shares its node, or ErrSocketPathTooLong.
func socketPath(dir string) (string, error) {
	sock := filepath.Join(dir, SocketFile)
	if len(sock) > maxSocketPath() {
		return sock, ErrSocketPathTooLong
	}
	return sock, nil
}

// owner is the copy that holds the database's lock: it runs the broker and
// answers the other copies' calls on the socket.
type owner struct {
	leases *readerLeases // the default readers' open leases (#497)
	hub    *hub.Hub
	st     *store.Store
	lock   *store.DatabaseLock
	ctx    context.Context // the broker's; canceled when it stops
	cancel context.CancelFunc
	ln     net.Listener
	sock   string
	agents *server.Server // this Mac's agents' door; nil when it couldn't open
	// operator is the terminal chat's door (#629); nil when it couldn't open.
	operator *server.OperatorServer
	log      *slog.Logger
	mu       sync.Mutex
	conns    map[net.Conn]struct{} // nil once closing
	wg       sync.WaitGroup
	dir      string
	notify   atomic.Bool // the stored notifications setting, followed while running

	logFile *rotatingFile // the broker's log file, nil when it couldn't be opened
}

// startOwner takes the lock, opens the database, runs the broker under
// base and shares it; store.ErrDatabaseInUse means another copy owns it.
func startOwner(ctx, base context.Context, cfg Config) (*owner, error) {
	db := filepath.Join(cfg.Dir, databaseFile)
	lock, err := store.LockDatabase(db)
	if err != nil {
		return nil, err
	}
	st, err := store.Open(db)
	if err != nil {
		lock.Close()
		return nil, err
	}
	log, logFile := brokerLog(cfg.Log, cfg.Dir) // the lock is ours: this copy alone writes it
	cfg.Log = log
	o := &owner{st: st, lock: lock, log: cfg.Log, logFile: logFile, conns: map[net.Conn]struct{}{}, dir: cfg.Dir}
	if err := o.run(ctx, base, cfg); err != nil {
		return nil, errors.Join(err, st.Close(), logFile.Close(), lock.Close())
	}
	if err := o.share(cfg.Dir); err != nil {
		return nil, errors.Join(err, o.stop())
	}
	if err := o.openAgentDoor(cfg.Dir); err != nil {
		return nil, errors.Join(err, o.close())
	}
	o.openOperatorDoor(cfg.Dir)
	if err := (nodeFiles{cfg.Dir}).recordOwner(cfg); err != nil {
		o.log.Warn("couldn't record this copy as the node's owner", "error", err)
	}
	o.notify.Store(true)
	o.apply()
	o.wg.Add(1)
	go o.followSettings()
	if cfg.Notify != nil {
		o.wg.Add(1)
		go o.watch(o.gated(cfg.Notify))
	}
	return o, nil
}

// settingsPoll is how often the owner looks for changed settings.
const settingsPoll = 2 * time.Second

// followSettings applies the stored settings while the broker runs: the
// name it pairs under and whether it notifies. Another copy stores them
// when it starts with new ones.
func (o *owner) followSettings() {
	defer o.wg.Done()
	w := settingsWatch{dir: o.dir}
	t := time.NewTicker(settingsPoll)
	defer t.Stop()
	for {
		if w.changed() {
			o.apply()
		}
		select {
		case <-o.ctx.Done():
			return
		case <-t.C:
		}
	}
}

// apply runs with the stored settings.
func (o *owner) apply() {
	s, err := ReadSettings(o.dir)
	if err != nil {
		o.log.Warn("the node's settings file isn't usable", "error", err)
		return
	}
	o.notify.Store(s.notifies())
	o.hub.SetPaused(s.paused())
	if s.Name != "" {
		o.hub.SetPairingName(s.Name)
	}
}

// gated is notify, showing nothing while notifications are off.
func (o *owner) gated(notify Notifier) Notifier {
	return func(ctx context.Context, title, text string) error {
		if !o.notify.Load() {
			return nil
		}
		return notify(ctx, title, text)
	}
}

// run builds the hub over the open store and starts it.
func (o *owner) run(ctx, base context.Context, cfg Config) error {
	lastSeq, err := o.st.LastSeq(ctx)
	if err != nil {
		return err
	}
	h := hub.New(o.st, lastSeq, cfg.Log)
	invites := newInviteListener(o.st, h, cfg.Log)
	h.SetPairing(hub.PairingConfig{Dial: dialer(cfg.Dial), Exchanger: pake.New(), Name: cfg.Name, InviteBind: invites.canListen})
	if exe, err := os.Executable(); err == nil {
		h.SetAppVersion(buildinfo.AppVersion(exe)) // the app this agent ships in, for the Pairbook
	}
	h.SetSpaces(hub.SpaceConfig{})
	o.leases = newReaderLeases(h.DefaultReadersChanged)
	h.SetDefaultReaders(o.leases.readers)
	if s, err := ReadSettings(cfg.Dir); err == nil {
		h.SetPaused(s.paused()) // before anything dials or listens
	}
	if _, err := h.RecoverJoins(ctx); err != nil {
		return fmt.Errorf("recover pairing redemptions: %w", err)
	}
	o.ctx, o.cancel = context.WithCancel(base)
	o.hub = h
	go h.Run(o.ctx)
	// Claude Desktop listens on nothing: other workspaces reach it through
	// a relay of its spaces, and each relayed connection is served as a
	// broker's pairing socket would serve it.
	relayed := server.NewPairing("", h, cfg.Log)
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		h.ServeRelays(o.ctx, relayed.ServeConn)
	}()
	invites.serve = func(ctx context.Context, c net.Conn, destination string, admit *store.InviteListening) {
		relayed.ServeInvite(ctx, c, destination, admit)
	}
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		invites.run(o.ctx)
	}()
	return nil
}

// newInviteListener is the invite listener (#494) of the broker h over st;
// its connections are served once serve is set, as the relayed ones are,
// within that server's bounds.
func newInviteListener(st *store.Store, h *hub.Hub, log *slog.Logger) *inviteListener {
	return &inviteListener{read: st.InviteListening, off: h.Paused, listen: listenHere(net.InterfaceAddrs), log: log,
		binds: map[string]*inviteBind{}}
}

// dialer is dial, or a direct TCP dial without one.
func dialer(dial func(ctx context.Context, destination string) (net.Conn, error)) func(ctx context.Context, destination string) (net.Conn, error) {
	if dial != nil {
		return dial
	}
	return func(ctx context.Context, destination string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", destination)
	}
}

// share listens on the data directory's socket, replacing one a former
// owner left: the lock says none is running. A path too long to bind
// leaves the node unshared, as it was before sharing existed.
func (o *owner) share(dir string) error {
	sock, err := socketPath(dir)
	if err != nil {
		o.log.Warn("this node can't be shared", "error", err, "socket", sock)
		return nil
	}
	o.sock = sock
	if err := os.Remove(o.sock); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("share the node: %w", err)
	}
	ln, err := net.Listen("unix", o.sock)
	if err != nil {
		return fmt.Errorf("share the node: %w", err)
	}
	if err := os.Chmod(o.sock, 0o600); err != nil {
		ln.Close()
		return fmt.Errorf("share the node: %w", err)
	}
	o.ln = ln
	go o.serve()
	return nil
}

// serve answers each connection of ours until the listener closes.
func (o *owner) serve() {
	for {
		c, err := o.ln.Accept()
		if err != nil {
			return
		}
		if !o.track(c) {
			c.Close()
			return
		}
		go o.handle(c)
	}
}

// track keeps a connection to close with the owner; false once closing.
func (o *owner) track(c net.Conn) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.conns == nil {
		return false
	}
	o.conns[c] = struct{}{}
	o.wg.Add(1)
	return true
}

func (o *owner) untrack(c net.Conn) {
	o.mu.Lock()
	delete(o.conns, c)
	o.mu.Unlock()
	c.Close()
	o.wg.Done()
}

// handle answers one connection's requests in order, from our own user
// only: anything else, or a line too long or unreadable, ends it.
func (o *owner) handle(c net.Conn) {
	defer o.untrack(c)
	if uid, err := peerUID(c); err != nil || uid != os.Geteuid() {
		o.log.Warn("refused a connection to the shared node", "error", err)
		return
	}
	in := bufio.NewScanner(c)
	in.Buffer(make([]byte, 0, 64<<10), maxLine)
	var lease connLease
	defer lease.end()
	for in.Scan() {
		var msg protocol.Message
		if err := json.Unmarshal(in.Bytes(), &msg); err != nil {
			return
		}
		if !o.answer(c, msg, &lease) {
			return
		}
	}
}

// answer answers one request on c; false ends the connection.
func (o *owner) answer(c net.Conn, msg protocol.Message, lease *connLease) bool {
	if msg.Type == readerAttachType {
		return lease.take(o.leases, readerName(msg.Detail)) && writeLine(c, protocol.Message{Type: readerAttachedType}) == nil
	}
	return writeLine(c, o.call(o.ctx, msg)) == nil
}

// connLease is one connection's reader lease: at most one, ended with the
// connection.
type connLease struct{ release func() }

// take opens the lease for name; false for a second lease on the
// connection, an unusable name, or no lease count to keep it in.
func (l *connLease) take(leases *readerLeases, name string) bool {
	if leases == nil {
		return false
	}
	if l.release != nil || name == "" {
		return false
	}
	l.release = leases.attach(name)
	return true
}

func (l *connLease) end() {
	if l.release != nil {
		l.release()
	}
}

// writeLine sends one message and its newline.
func writeLine(c net.Conn, msg protocol.Message) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = c.Write(append(b, '\n'))
	return err
}

// call hands a request to the broker as this user; a copy's request to
// apply the stored settings the owner answers itself.
func (o *owner) call(ctx context.Context, msg protocol.Message) protocol.Message {
	if msg.Type == applySettingsType {
		return o.applied()
	}
	return o.hub.SubmitOperator(ctx, os.Getuid(), msg)
}

// close stops sharing (the socket goes while the lock is still held, so
// no copy reaches a stopping broker), then stops the broker.
func (o *owner) close() error {
	o.closeAgentDoor()
	o.closeOperatorDoor()
	if o.ln != nil {
		o.ln.Close()
		os.Remove(o.sock)
	}
	nodeFiles{o.dir}.clearOwner()
	o.mu.Lock()
	for c := range o.conns {
		c.Close()
	}
	o.conns = nil
	o.mu.Unlock()
	return o.stop()
}

// stop ends the broker and releases the database.
func (o *owner) stop() error {
	o.cancel()
	o.wg.Wait()
	<-o.hub.Done()
	return errors.Join(o.st.Close(), o.logFile.Close(), o.lock.Close())
}
