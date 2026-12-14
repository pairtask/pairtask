package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
)

// The terminal chat on this Mac (#629): the same conversations, history
// and read state as the app, through the running node's operator socket
// in its private data directory. Nothing is started here: without a
// running node it says how to start one.

const chatUsage = "usage: pairtask-desktop chat [--dir DIR] [--timeout 5s] [--unsigned]"

// errNoNode: nothing answers on the node's operator socket.
var errNoNode = errors.New("Pairtask isn't running here: open the Pairtask app (or start its agent), then run this again")

// chatFlags are the chat's flags.
type chatFlags struct {
	dir      string
	timeout  time.Duration
	unsigned bool
}

func parseChat(args []string, stderr io.Writer) (chatFlags, error) {
	var f chatFlags
	fs := flag.NewFlagSet("pairtask-desktop chat", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&f.dir, "dir", "", "private data directory (default: the user config directory's pairtask-desktop)")
	fs.DurationVar(&f.timeout, "timeout", 5*time.Second, "connect and open timeout, greater than zero and at most 30s")
	fs.BoolVar(&f.unsigned, "unsigned", false, "send without your signature even though you have keys")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	if fs.NArg() != 0 || !f.timeoutOK() {
		return f, errors.New(chatUsage)
	}
	return f, nil
}

// timeoutOK: greater than zero and at most 30 s.
func (f chatFlags) timeoutOK() bool { return f.timeout > 0 && f.timeout <= 30*time.Second }

// chatLaunch is the chat against the node in dir: its operator socket,
// and the person keys the node itself keeps.
func chatLaunch(f chatFlags, dir string) chatcmd.Launch {
	return chatcmd.Launch{Name: "pairtask chat", Socket: desktop.OperatorSocketPath(dir), Timeout: f.timeout,
		KeysDir: filepath.Join(dir, desktop.PersonDir), Unsigned: f.unsigned,
		UnsignedHint: "; pass --unsigned to send without your signature",
		NoKeysHint:   ": this Mac has no person key yet (joining a team space creates one)"}
}

// nodeAnswers: something accepts connections on the node's operator
// socket; a socket file a stopped node left behind doesn't count.
func nodeAnswers(socket string, wait time.Duration) bool {
	conn, err := net.DialTimeout("unix", socket, wait)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func runChat(args []string, stdout, stderr io.Writer) error {
	f, err := parseChat(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	dir, err := dataDir(f.dir)
	if err != nil {
		return err
	}
	l := chatLaunch(f, dir)
	if !nodeAnswers(l.Socket, f.timeout) {
		return errNoNode
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if code := chatcmd.Run(ctx, l, stdout, stderr); code != 0 {
		return fmt.Errorf("chat ended with status %d", code)
	}
	return nil
}
