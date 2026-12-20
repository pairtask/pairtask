package bridge

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// CodeListenerGap names the one error frame a redialing listener submits
// to its host after it reconnected: what was missed, and from when to when.
const CodeListenerGap = "listener_gap"

// The waits between redials: from redialFirst, doubling up to redialMost.
var (
	redialFirst = time.Second
	redialMost  = 30 * time.Second
)

// connectionGap is the listener's connection breaking under it, as its
// client reported; cause says why.
type connectionGap struct{ cause error }

func (g *connectionGap) Error() string { return g.cause.Error() }
func (g *connectionGap) Unwrap() error { return g.cause }

// recover decides what follows err, the end of reading old: the next
// connection to read, or nil once the listener has stopped. Only a
// redialing listener whose broker connection was lost goes on; a host
// failure, an overflow, a refusal or a close stop it as before.
func (l *Listener) recover(old *Client, err error) *Client {
	cause, lost := l.lostBroker(err)
	if !lost {
		l.fail(err)
		return nil
	}
	since := time.Now().UTC()
	l.reconnecting(cause)
	l.LazyClient.retire(old)
	c, err := l.redial()
	if err == nil {
		err = l.adopt(c, since, cause)
	}
	if err != nil {
		l.fail(err)
		return nil
	}
	return c
}

// lostBroker: err ended a redialing listener's connection by losing the
// broker, which dialing again may fix; cause is why it broke.
func (l *Listener) lostBroker(err error) (cause error, lost bool) {
	var gap *connectionGap
	if !l.redials || !errors.As(err, &gap) {
		return nil, false
	}
	if l.ctx.Err() != nil {
		return nil, false
	}
	return gap.cause, redialable(gap.cause)
}

// reconnecting shows the gap while the listener dials again.
func (l *Listener) reconnecting(cause error) {
	l.mu.Lock()
	l.status.State = "reconnecting"
	l.status.Error = cause.Error() + "; reconnecting by itself"
	l.signalLocked()
	l.mu.Unlock()
	if l.ctx.Err() == nil {
		log.Printf("collab listener disconnected: %s; reconnecting", cause)
	}
}

// redial registers again, waiting longer after each lost attempt, until
// it connects, the listener closes, or the broker refuses it.
func (l *Listener) redial() (*Client, error) {
	wait := redialFirst
	for {
		select {
		case <-l.ctx.Done():
			return nil, l.ctx.Err()
		case <-time.After(wait):
		}
		c, err := l.redialOnce()
		if l.settled(err) {
			return c, err
		}
		wait = min(2*wait, redialMost)
	}
}

// settled: an attempt that ended with err is the last one: it connected,
// was refused, or the listener closed.
func (l *Listener) settled(err error) bool {
	if err == nil {
		return true
	}
	return !redialable(err) || l.ctx.Err() != nil
}

// redialOnce is one bounded attempt; a connection that broke again before
// it was adopted is retired, for the next attempt.
func (l *Listener) redialOnce() (*Client, error) {
	ctx, cancel := context.WithTimeout(l.ctx, ioTimeout)
	defer cancel()
	c, err := l.listenerConnection(ctx)
	if c == nil {
		return nil, err
	}
	if broken := errors.Join(err, c.connectionError()); broken != nil {
		l.LazyClient.retire(c)
		return nil, &connectionGap{cause: broken}
	}
	return c, nil
}

// adopt makes c the listener's connection: its session first, so the
// replay that follows is judged against it, then the one gap notice, before
// any replayed frame reaches the host.
func (l *Listener) adopt(c *Client, since time.Time, cause error) error {
	l.mu.Lock()
	l.listeningLocked(c)
	l.signalLocked()
	l.mu.Unlock()
	return l.deliver([]protocol.Message{gapNotice(since, time.Now().UTC(), cause)})
}

// gapNotice is the local frame that says a listener reconnected. It is no
// one's message: no sender, origin or request, nothing to acknowledge.
func gapNotice(since, until time.Time, cause error) protocol.Message {
	return protocol.Message{Type: protocol.TypeError, Code: CodeListenerGap,
		Detail: fmt.Sprintf("pairtask listener reconnected after its broker connection was lost from %s to %s (%s); accepted unacknowledged durable messages replay now and keep their IDs; other frames from the gap may be lost; use receive to check",
			since.Format(time.RFC3339), until.Format(time.RFC3339), cause)}
}

// replayed: msg is a message a redialing listener's fallback copy already
// holds, as a durable replay after a reconnect brings it again; it is
// neither kept twice nor submitted again.
func (l *Listener) replayed(msg protocol.Message) bool {
	if !l.redials || !identified(msg) {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.queue, func(q queuedMessage) bool {
		return identified(q.message) && q.message.MessageID == msg.MessageID
	})
}

// identified: msg is a message with an ID.
func identified(msg protocol.Message) bool {
	return msg.Type == protocol.TypeMsg && msg.MessageID != ""
}
