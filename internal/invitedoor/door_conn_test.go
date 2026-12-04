package invitedoor

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

type keyFunc func() ([]byte, error)

func (k keyFunc) DoorKey() ([]byte, error) { return k() }

// fixedKey answers a fresh copy each time, as the Keychain would: the door
// clears what it is given.
func fixedKey(key []byte) KeySource {
	return keyFunc(func() ([]byte, error) { return append([]byte(nil), key...), nil })
}

type doorRun struct {
	key   []byte
	door  *Door
	calls []Action
}

func newDoorRun(t *testing.T) *doorRun {
	t.Helper()
	key, boot := testKey(t)
	r := &doorRun{key: key}
	r.door = &Door{Keys: fixedKey(key), Nonces: NewNonces(nil), BootID: boot,
		Handle: func(_ context.Context, a Action, body []byte) ([]byte, error) {
			r.calls = append(r.calls, a)
			if string(body) == "fail" {
				return nil, errors.New("that invite expired")
			}
			return append([]byte("done:"), body...), nil
		}}
	return r
}

// exchange is the app's side: read the challenge, let build make the
// frame from it, send it, and read the reply.
func (r *doorRun) exchange(t *testing.T, build func(boot [BootIDSize]byte, nonce [NonceSize]byte) []byte) (byte, string) {
	t.Helper()
	app, owner := net.Pipe()
	go r.door.ServeConn(context.Background(), owner)
	defer app.Close()
	_ = app.SetDeadline(time.Now().Add(5 * time.Second))
	var challenge [BootIDSize + NonceSize]byte
	if _, err := io.ReadFull(app, challenge[:]); err != nil {
		t.Fatal(err)
	}
	var boot [BootIDSize]byte
	var nonce [NonceSize]byte
	copy(boot[:], challenge[:BootIDSize])
	copy(nonce[:], challenge[BootIDSize:])
	if frame := build(boot, nonce); frame != nil {
		go app.Write(frame)
	}
	return readReply(t, app)
}

func readReply(t *testing.T, rd io.Reader) (byte, string) {
	t.Helper()
	var head [5]byte
	if _, err := io.ReadFull(rd, head[:]); err != nil {
		t.Fatal(err)
	}
	body := make([]byte, binary.BigEndian.Uint32(head[1:]))
	if _, err := io.ReadFull(rd, body); err != nil {
		t.Fatal(err)
	}
	return head[0], string(body)
}

func (r *doorRun) signed(t *testing.T, action Action, body string) func([BootIDSize]byte, [NonceSize]byte) []byte {
	return func(boot [BootIDSize]byte, nonce [NonceSize]byte) []byte {
		return encode(t, r.key, boot, Request{Action: action, Nonce: nonce, Body: []byte(body)})
	}
}

// The signed app's request runs, once, and its answer comes back.
func TestDoorRunsTheSignedAppsRequest(t *testing.T) {
	r := newDoorRun(t)
	status, body := r.exchange(t, r.signed(t, Create, "anna"))
	if status != statusDone || body != "done:anna" || len(r.calls) != 1 || r.calls[0] != Create {
		t.Fatalf("status %d body %q calls %v", status, body, r.calls)
	}
	status, body = r.exchange(t, r.signed(t, Decline, "fail"))
	if status != statusRefused || body != "that invite expired" {
		t.Fatalf("action failure: status %d body %q", status, body)
	}
}

// Anything but the signed app's own request for this connection is
// refused before any action runs, and says only "refused".
func TestDoorRefusesBeforeAnyActionRuns(t *testing.T) {
	r := newDoorRun(t)
	other, _ := testKey(t)
	var replayed []byte
	cases := map[string]func([BootIDSize]byte, [NonceSize]byte) []byte{
		"another key": func(boot [BootIDSize]byte, nonce [NonceSize]byte) []byte {
			return encode(t, other, boot, Request{Action: Create, Nonce: nonce})
		},
		"another connection's nonce": func(boot [BootIDSize]byte, _ [NonceSize]byte) []byte {
			return encode(t, r.key, boot, Request{Action: Create, Nonce: [NonceSize]byte{9}})
		},
		"unsigned bytes": func([BootIDSize]byte, [NonceSize]byte) []byte { return make([]byte, headerSize+macSize) },
	}
	for name, build := range cases {
		if status, body := r.exchange(t, build); status != statusRefused || body != "refused" {
			t.Errorf("%s: status %d body %q", name, status, body)
		}
	}
	// A frame captured from one connection doesn't run again on another.
	r.exchange(t, func(boot [BootIDSize]byte, nonce [NonceSize]byte) []byte {
		replayed = r.signed(t, Withdraw, "x")(boot, nonce)
		return replayed
	})
	if status, body := r.exchange(t, func([BootIDSize]byte, [NonceSize]byte) []byte { return replayed }); status != statusRefused || body != "refused" {
		t.Errorf("replay: status %d body %q", status, body)
	}
	if len(r.calls) != 1 {
		t.Fatalf("actions ran: %v, want only the one signed request", r.calls)
	}
}

// With the key unreadable now (a Keychain locked or denied after start),
// nothing runs and the app is told why.
func TestDoorFailsClosedWithoutTheKey(t *testing.T) {
	r := newDoorRun(t)
	r.door.Keys = keyFunc(func() ([]byte, error) { return nil, errors.New("errSecInteractionNotAllowed") })
	status, body := r.exchange(t, r.signed(t, Create, "anna"))
	if status != statusRefused || body != ErrNoKey.Error() || len(r.calls) != 0 {
		t.Fatalf("status %d body %q calls %v", status, body, r.calls)
	}
}
