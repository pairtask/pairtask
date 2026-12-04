package invitedoor

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"time"
)

// KeySource reads the door key for one operation, without asking anyone
// (no prompt) and keeping no copy: a Keychain locked or denied after the
// owner started fails the next operation (codex-1, 2026-12-04).
type KeySource interface {
	DoorKey() ([]byte, error)
}

// Handler runs one admitted invite action and answers its body.
type Handler func(ctx context.Context, action Action, body []byte) ([]byte, error)

// Door serves the invite door: one request per connection.
//
//	owner → app: 16-byte boot ID, 16-byte nonce
//	app → owner: one request frame (see Read)
//	owner → app: u8 status (0 done, 1 refused), u32 length, body
//
// A refusal's body is a short reason; it never carries the key or a link.
type Door struct {
	Keys   KeySource
	Nonces *Nonces
	BootID [BootIDSize]byte
	Handle Handler
	Log    *slog.Logger
}

// connBudget bounds one connection, the request and its action included.
const connBudget = NonceTTL

const (
	statusDone    = 0
	statusRefused = 1
)

// ErrNoKey: the door key can't be read now (Keychain locked, denied or
// missing): invite actions are unavailable until it can.
var ErrNoKey = errors.New("unlock your keychain to manage invites")

// ServeConn handles conn's one request and closes it.
func (d *Door) ServeConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, connBudget)
	defer cancel()
	_ = conn.SetDeadline(time.Now().Add(connBudget))
	answer, err := d.serve(ctx, conn)
	if err != nil {
		d.log().Info("invite door refused a request", "reason", err)
		_ = writeReply(conn, statusRefused, []byte(refusal(err)))
		return
	}
	_ = writeReply(conn, statusDone, answer)
}

func (d *Door) serve(ctx context.Context, conn net.Conn) ([]byte, error) {
	nonce, err := d.Nonces.Issue()
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(d.BootID[:], nonce[:]...)); err != nil {
		return nil, err
	}
	r, err := d.admit(conn, nonce)
	if err != nil {
		return nil, err
	}
	answer, err := d.Handle(ctx, r.Action, r.Body)
	if err != nil {
		return nil, actionError{err}
	}
	return answer, nil
}

// actionError is an admitted action's own failure, which the app is told
// as it is (the handler never puts a key or a link in one).
type actionError struct{ err error }

func (a actionError) Error() string { return a.err.Error() }
func (a actionError) Unwrap() error { return a.err }

// admit reads the request under a key read now, and spends the nonce this
// connection was given, which the request must carry, before anything runs.
func (d *Door) admit(conn net.Conn, issued [NonceSize]byte) (Request, error) {
	key, err := d.Keys.DoorKey()
	if err != nil || len(key) != KeySize {
		return Request{}, errors.Join(ErrNoKey, err)
	}
	defer clear(key)
	r, err := Read(conn, key, d.BootID)
	if err != nil {
		return Request{}, err
	}
	if r.Nonce != issued {
		return Request{}, ErrNonce
	}
	return r, d.Nonces.Spend(r.Nonce)
}

// refusal is what the app is told: an admitted action's own failure as it
// is, the key's absence by name, and any other refusal as just that, so
// nothing about the check leaks.
func refusal(err error) string {
	var action actionError
	switch {
	case errors.As(err, &action):
		return action.Error()
	case errors.Is(err, ErrNoKey):
		return ErrNoKey.Error()
	default:
		return "refused"
	}
}

func writeReply(w io.Writer, status byte, body []byte) error {
	reply := []byte{status}
	reply = binary.BigEndian.AppendUint32(reply, uint32(len(body)))
	_, err := w.Write(append(reply, body...))
	return err
}

func (d *Door) log() *slog.Logger {
	if d.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return d.Log
}
