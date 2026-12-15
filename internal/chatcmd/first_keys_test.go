package chatcmd

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
)

// identityBroker answers the person key registration as a broker would,
// and counts the requests.
func identityBroker(t *testing.T) (socket string, asked *atomic.Int32) {
	t.Helper()
	dir, err := os.MkdirTemp("", "chatcmd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket = filepath.Join(dir, "op.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	asked = new(atomic.Int32)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			var req protocol.Message
			if protocol.ReadFrame(bufio.NewReader(conn), &req) == nil {
				asked.Add(1)
				protocol.WriteFrame(conn, protocol.Message{Type: protocol.TypeOperatorIdentityResult, MessageID: req.MessageID,
					Identity: &protocol.IdentityView{Workspace: "sha256:" + strings.Repeat("a", 64)}})
			}
			conn.Close()
		}
	}()
	return socket, asked
}

func launchWith(socket, keys string) Launch {
	return Launch{Name: "pairtask chat", Socket: socket, Timeout: 2 * time.Second, KeysDir: keys, NoKeysHint: ": no key yet",
		MakeKeys: func() error {
			_, err := personkey.Create(keys)
			return err
		}}
}

// #654: a chat with no keys makes them on first use, says so, and signs.
func TestFirstUseMakesTheKeysAndSigns(t *testing.T) {
	socket, _ := identityBroker(t)
	keys := filepath.Join(t.TempDir(), "person")
	var said bytes.Buffer
	seal, err := launchWith(socket, keys).sealer(context.Background(), &said)
	if err != nil || seal == nil {
		t.Fatalf("no sealer: %v", err)
	}
	if !strings.Contains(said.String(), "this machine has its signing key") {
		t.Fatalf("said %q", said.String())
	}
	if seal(protocol.Message{Type: protocol.TypeOperatorSend, MessageID: "m1", To: "*"}) == "" {
		t.Fatal("an empty seal")
	}
	if _, err := personkey.Load(keys); err != nil {
		t.Fatalf("keys not kept: %v", err)
	}
}

// --unsigned makes no key and asks the broker nothing.
func TestUnsignedMakesNoKeys(t *testing.T) {
	socket, asked := identityBroker(t)
	keys := filepath.Join(t.TempDir(), "person")
	l := launchWith(socket, keys)
	l.Unsigned = true
	seal, err := l.sealer(context.Background(), &bytes.Buffer{})
	if err != nil || seal != nil {
		t.Fatalf("unsigned gave a sealer: %v", err)
	}
	if _, err := personkey.Load(keys); !errors.Is(err, personkey.ErrNoKeys) {
		t.Fatalf("keys were made: %v", err)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("asked the broker %d times", n)
	}
}

// Keys already there are used as they are; none are made.
func TestExistingKeysAreKept(t *testing.T) {
	socket, _ := identityBroker(t)
	keys := filepath.Join(t.TempDir(), "person")
	had, err := personkey.Create(keys)
	if err != nil {
		t.Fatal(err)
	}
	l := launchWith(socket, keys)
	l.MakeKeys = func() error { return errors.New("made keys though some exist") }
	var said bytes.Buffer
	if seal, err := l.sealer(context.Background(), &said); err != nil || seal == nil {
		t.Fatalf("no sealer: %v", err)
	}
	now, _ := personkey.Load(keys)
	if !bytes.Equal(had.PersonPublic(), now.PersonPublic()) || strings.Contains(said.String(), "signing key") {
		t.Fatalf("the key changed, or the chat said it made one: %q", said.String())
	}
}

// A chat that makes no keys (the sandbox's) stays unsigned and says how
// to get one, as before.
func TestWithoutMakeKeysTheChatStaysUnsigned(t *testing.T) {
	socket, _ := identityBroker(t)
	l := launchWith(socket, filepath.Join(t.TempDir(), "person"))
	l.MakeKeys = nil
	var said bytes.Buffer
	seal, err := l.sealer(context.Background(), &said)
	if err != nil {
		t.Fatal(err)
	}
	if seal != nil {
		t.Fatal("a sealer without keys")
	}
	if !strings.Contains(said.String(), "go unsigned: no key yet") {
		t.Fatalf("said %q", said.String())
	}
}

// A key that can't be made stops the chat with why, not an unsigned one.
func TestAFailedFirstKeyDoesNotStartUnsigned(t *testing.T) {
	socket, _ := identityBroker(t)
	l := launchWith(socket, filepath.Join(t.TempDir(), "person"))
	l.MakeKeys = func() error { return errors.New("disk full") }
	if _, err := l.sealer(context.Background(), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("err %v", err)
	}
}

// A chat that opens while the node is between making the two key files
// waits for them through MakeKeys, and signs.
func TestKeysHalfMadeAreWaitedFor(t *testing.T) {
	socket, _ := identityBroker(t)
	keys := filepath.Join(t.TempDir(), "person")
	if _, err := personkey.Create(keys); err != nil {
		t.Fatal(err)
	}
	device, err := os.ReadFile(filepath.Join(keys, "device.key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(keys, "device.key")); err != nil {
		t.Fatal(err)
	}
	l := launchWith(socket, keys)
	l.MakeKeys = func() error { return os.WriteFile(filepath.Join(keys, "device.key"), device, 0o600) } // the other process finishes
	if seal, err := l.sealer(context.Background(), &bytes.Buffer{}); err != nil || seal == nil {
		t.Fatalf("no sealer: %v", err)
	}
}

// Keys from before anchors, with none beside them, sign as they did, and
// the broker is asked only after the keys were checked.
func TestKeysWithoutAnAnchorStillSign(t *testing.T) {
	socket, asked := identityBroker(t)
	keys := filepath.Join(t.TempDir(), "person")
	if _, err := personkey.Create(keys); err != nil {
		t.Fatal(err)
	}
	if seal, err := launchWith(socket, keys).sealer(context.Background(), &bytes.Buffer{}); err != nil || seal == nil {
		t.Fatalf("no sealer: %v", err)
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("asked the broker %d times", n)
	}
}
