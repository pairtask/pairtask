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

func loadOrCreate(dir string) (*personkey.Keys, error) {
	var keys *personkey.Keys
	var err error
	for range personKeyTries {
		if keys, err = personkey.Load(dir); errors.Is(err, personkey.ErrNoKeys) {
			keys, err = personkey.Create(dir)
		}
		if !beingMade(err) {
			return keys, err
		}
		time.Sleep(personKeyWait)
	}
	return keys, err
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
