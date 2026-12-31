package space

import (
	"context"
	"sync"
	"time"
)

// relayDeadline is one direction's deadline on a splice, as a context that
// ends when it passes. As net.Conn asks, setting it applies to a read or
// write already under way too: that is how a session is stopped.
type relayDeadline struct {
	conn context.Context // the connection's own

	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	timer  *time.Timer
}

func newRelayDeadline(conn context.Context) *relayDeadline {
	d := &relayDeadline{conn: conn}
	d.renew()
	return d
}

// context is what an operation that starts now runs under.
func (d *relayDeadline) context() context.Context {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ctx
}

// passed: ctx, from context, ended by the deadline and not with the
// connection.
func (d *relayDeadline) passed(ctx context.Context) bool {
	return ctx.Err() != nil && d.conn.Err() == nil
}

// set makes t the deadline; the zero time means none.
func (d *relayDeadline) set(t time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.disarm() || d.ctx.Err() != nil {
		d.renew() // the old deadline passed; what ran under it has ended
	}
	if t.IsZero() {
		return
	}
	left := time.Until(t)
	if left <= 0 {
		d.cancel()
		return
	}
	d.timer = time.AfterFunc(left, d.cancel)
}

// disarm stops the timer, unless it has fired already.
func (d *relayDeadline) disarm() bool {
	t := d.timer
	d.timer = nil
	return t == nil || t.Stop()
}

func (d *relayDeadline) renew() {
	if d.cancel != nil {
		d.cancel()
	}
	d.ctx, d.cancel = context.WithCancel(d.conn)
}
