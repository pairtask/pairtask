package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pairtask/pairtask/internal/server"
)

// OperatorSocketFile is where the owning copy serves this Mac's person as
// the node's operator (#629): the terminal chat opens its session there,
// with the same history, inbox and read state the app shows. It is a
// socket in the private data directory for this same user only, apart
// from the agents' door, and never a network listener. Any process of
// this OS account can use it, as it can read the data directory itself.
const OperatorSocketFile = "operator.sock"

// PersonDir is the data directory's folder for this node's person keys,
// which sign what the person sends from the terminal chat too.
const PersonDir = "person"

// OperatorSocketPath is where dir's node serves its operator.
func OperatorSocketPath(dir string) string { return filepath.Join(dir, OperatorSocketFile) }

// errNotASocket is a leftover at the door's path that this node didn't put
// there: it is left alone, and the door stays shut.
var errNotASocket = errors.New("something other than a socket is in the way")

// openOperatorDoor serves the node's operator on the data directory's
// operator socket until the owner stops. A socket a former owner left is
// replaced: the lock says none is running. Anything else at that path is
// never removed, and a path too long to bind is skipped; either leaves the
// node without the door, as it was before it.
func (o *owner) openOperatorDoor(dir string) {
	path := OperatorSocketPath(dir)
	if err := clearStaleSocket(path); err != nil {
		o.log.Warn("this node can't serve its terminal chat", "error", err, "socket", path)
		return
	}
	o.operator = server.NewPrivateOperator(path, o.hub, o.log)
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		if err := o.operator.Listen(o.ctx); err != nil {
			o.log.Warn("this node stopped serving its terminal chat", "error", err, "socket", path)
		}
	}()
}

// clearStaleSocket removes a socket left at path, and only a socket.
func clearStaleSocket(path string) error {
	if len(path) > maxSocketPath() {
		return ErrSocketPathTooLong
	}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.Mode()&fs.ModeSocket == 0:
		return fmt.Errorf("%w: %s", errNotASocket, info.Mode().Type())
	}
	return os.Remove(path)
}

// closeOperatorDoor stops serving the operator and removes the socket.
func (o *owner) closeOperatorDoor() {
	if o.operator != nil {
		_ = o.operator.Close()
	}
}
