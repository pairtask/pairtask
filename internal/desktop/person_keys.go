package desktop

import (
	"errors"
	"os"
	"time"

	"github.com/pairtask/pairtask/internal/personkey"
)

// This Mac's own signing key (#654). Nobody makes a key by hand: the
// node's person keys are made the first time the person needs them, when
// joining a space that asks for a person, or the first time they open the
// terminal chat to write as themselves. They sign only what the person
// sends as themselves there; nothing an agent or a connected app sends is
// ever signed with them. No recovery code is made, so none passes through
// a conversation.

// EnsurePersonKeys loads the person keys in dir, making them and their
// anchor on first use. The node and the terminal chat are two processes
// over the same folder: one that loses the race to make the keys reads
// what the other made.
func EnsurePersonKeys(dir string) (*personkey.Keys, error) {
	keys, err := loadOrCreate(dir)
	if err != nil {
		return nil, err
	}
	return keys, ensureAnchor(dir, keys)
}

// Another process can be between its two key files for a moment.
const (
	personKeyTries = 5
	personKeyWait  = 50 * time.Millisecond
)

// ErrPersonKeysLost: the keys are gone though their anchor remains, so
// this Mac was set up before. No other key is put under that anchor.
var ErrPersonKeysLost = errors.New("this Mac's signing key is missing though it was set up before; restore its person folder from a backup, or remove that folder to start over as a new identity")

func loadOrCreate(dir string) (*personkey.Keys, error) {
	var keys *personkey.Keys
	var err error
	for range personKeyTries {
		if keys, err = loadOrFirst(dir); !beingMade(err) {
			return keys, err
		}
		time.Sleep(personKeyWait)
	}
	return keys, err
}

// loadOrFirst loads the keys, or makes them when there never were any.
// Whether an anchor is there is read before the keys: an anchor that was
// there first, with no keys after, is of keys that were lost.
func loadOrFirst(dir string) (*personkey.Keys, error) {
	anchored := personkey.HasAnchor(dir)
	keys, err := personkey.Load(dir)
	if !errors.Is(err, personkey.ErrNoKeys) {
		return keys, err
	}
	if anchored {
		return nil, ErrPersonKeysLost
	}
	return personkey.Create(dir)
}

// ensureAnchor makes the keys' anchor, without recovery, only when there
// is none (also after a start that stopped between the keys and the
// anchor). An anchor that is there must be these keys': one that isn't, or
// can't be read, is an error, never replaced or passed over. One another
// process made meanwhile is checked the same.
func ensureAnchor(dir string, keys *personkey.Keys) error {
	_, err := keys.Anchor()
	if !errors.Is(err, personkey.ErrNoAnchor) {
		return err
	}
	_, _, err = personkey.CreateAnchor(dir, false, time.Now())
	if errors.Is(err, personkey.ErrAnchorExists) {
		_, err = keys.Anchor()
	}
	return err
}

// beingMade: another process is making the keys right now: it has one
// file and not yet the other, or took a file this one was about to make.
func beingMade(err error) bool {
	for _, racing := range []error{personkey.ErrExists, personkey.ErrIncomplete, os.ErrExist} {
		if errors.Is(err, racing) {
			return true
		}
	}
	return false
}
