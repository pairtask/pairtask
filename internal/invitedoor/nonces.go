package invitedoor

import (
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

// NonceTTL is how long an issued nonce can be used.
const NonceTTL = 30 * time.Second

// maxOutstanding bounds the nonces issued and not yet used or expired, so
// connections that never send can't grow the set.
const maxOutstanding = 64

var (
	ErrNonce = errors.New("invite door: unknown, used or expired nonce")
	ErrBusy  = errors.New("invite door: too many requests waiting")
)

// Nonces are the nonces one owner instance issued: each is good for one
// request, within NonceTTL, and is spent the moment it is checked.
type Nonces struct {
	mu     sync.Mutex
	issued map[[NonceSize]byte]time.Time // nonce → when it expires
	now    func() time.Time
}

// NewNonces is an empty set on clock now (time.Now when nil).
func NewNonces(now func() time.Time) *Nonces {
	if now == nil {
		now = time.Now
	}
	return &Nonces{issued: map[[NonceSize]byte]time.Time{}, now: now}
}

// Issue is a fresh nonce for one request.
func (n *Nonces) Issue() ([NonceSize]byte, error) {
	var nonce [NonceSize]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nonce, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.now()
	n.dropExpired(now)
	if len(n.issued) >= maxOutstanding {
		return [NonceSize]byte{}, ErrBusy
	}
	n.issued[nonce] = now.Add(NonceTTL)
	return nonce, nil
}

// Spend checks nonce and removes it in one step: a second use, an expired
// one or one never issued here fails.
func (n *Nonces) Spend(nonce [NonceSize]byte) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	expires, ok := n.issued[nonce]
	delete(n.issued, nonce)
	if !ok || !n.now().Before(expires) {
		return ErrNonce
	}
	return nil
}

func (n *Nonces) dropExpired(now time.Time) {
	for nonce, expires := range n.issued {
		if !now.Before(expires) {
			delete(n.issued, nonce)
		}
	}
}
