package desktop

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"

	"github.com/pairtask/pairtask/internal/invitedoor"
)

// inviteSocketName is the invite door's socket in the data directory.
const inviteSocketName = "invite.sock"

// InviteSocketPath is the invite door's socket for the node in dir.
func InviteSocketPath(dir string) string { return filepath.Join(dir, inviteSocketName) }

// openInviteDoor serves the invite door when this build can read its key,
// and from then on refuses invite requests on the node socket. A new boot
// ID per owner binds every request to this owner instance.
func (o *owner) openInviteDoor(dir string, keys invitedoor.KeySource) error {
	if keys == nil {
		return nil
	}
	path := InviteSocketPath(dir)
	if len(path) > maxSocketPath() {
		return ErrSocketPathTooLong // invites stay closed: no door, and none on the node socket
	}
	door := &invitedoor.Door{Keys: keys, Nonces: invitedoor.NewNonces(nil), Handle: doorHandler(o.call), Log: o.log}
	if _, err := rand.Read(door.BootID[:]); err != nil {
		return err
	}
	ln, err := listenPrivate(path)
	if err != nil {
		return err
	}
	o.doorOpen.Store(true) // before the first request: the door alone, from now on
	o.inviteLn = ln
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.serveInviteDoor(ln, door)
	}()
	return nil
}

func (o *owner) serveInviteDoor(ln net.Listener, door *invitedoor.Door) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go door.ServeConn(o.ctx, c)
	}
}

// listenPrivate listens on a Unix socket at path only this user can open.
func listenPrivate(path string) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// closeInviteDoor stops the door and removes its socket; the node socket
// keeps refusing invite requests until the owner stops.
func (o *owner) closeInviteDoor() {
	if o.inviteLn != nil {
		o.inviteLn.Close()
		os.Remove(o.inviteLn.Addr().String())
	}
}
