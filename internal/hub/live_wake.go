package hub

import "sync"

// askedRounds are the contacts a round was asked for since their last one
// began (#790). While a connection goes from its first round to a live link
// there is no link to wake, or only the one it replaces: the link that opens
// next starts with what was asked for. Safe from any goroutine.
type askedRounds struct {
	mu       sync.Mutex
	contacts map[string]bool
}

func (a *askedRounds) set(contact string, asked bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.contacts == nil {
		a.contacts = map[string]bool{}
	}
	if asked {
		a.contacts[contact] = true
		return
	}
	delete(a.contacts, contact)
}

func (a *askedRounds) has(contact string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.contacts[contact]
}

// wake hands a link that has just been registered what was asked for before
// it could be found.
func (a *askedRounds) wake(l *liveLink) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.contacts[l.contact] {
		l.poke()
	}
}
