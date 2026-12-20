package view

import (
	"encoding/json"
	"slices"
	"sync"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Session is what one window session keeps between reads, as the page's
// JS does today: the last good Pairbook, contacts and inbox reads, so a
// failed one shows them as last known. Everything kept is bound to this
// Mac's identity; a different identity drops it. A kept read only fills in
// what a failed read lacks and never backs an action: the view built from
// it says last_known.
type Session struct {
	mu       sync.Mutex
	identity string
	book     *Book
	contacts []protocol.PairingContactView
	inbox    map[string]keptInbox
	keys     map[string]keptKeys
}

// keptKeys is a machine's last good person_keys read, for its pairing.
type keptKeys struct {
	epoch int64
	read  keysRead
}

// keptInbox is a machine's last good conversation, bound to the pairing it
// was read under.
type keptInbox struct {
	epoch int64
	conv  Conversation
}

// fill keeps in's good reads and lends a failed one the last good read.
func (s *Session) fill(in PeerInputs) PeerInputs {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Self.Identity != "" && in.Self.Identity != s.identity {
		// Another identity: nothing kept carries over.
		s.identity, s.book, s.contacts, s.inbox, s.keys = in.Self.Identity, nil, nil, nil, nil
	}
	in = s.fillBook(in)
	in = s.fillContacts(in)
	return s.fillInbox(in)
}

func (s *Session) fillBook(in PeerInputs) PeerInputs {
	if !in.Book.Failed {
		b := in.Book
		s.book = &b
	} else if s.book != nil {
		kept := *s.book
		kept.Failed = true
		in.Book = kept
	}
	return in
}

// fillContacts keeps a good pair_status, dropping every kept conversation
// whose pairing it no longer has, whichever machine is shown; a failed one
// is lent the last good read.
func (s *Session) fillContacts(in PeerInputs) PeerInputs {
	if !in.failedRead("pair_status") {
		s.contacts = slices.Clone(in.Contacts)
		for key, kept := range s.inbox {
			if epoch, ok := pairedEpoch(in.Contacts, key); !ok || epoch != kept.epoch {
				delete(s.inbox, key)
			}
		}
		for key, kept := range s.keys {
			if epoch, ok := pairedEpoch(in.Contacts, key); !ok || epoch != kept.epoch {
				delete(s.keys, key)
			}
		}
		return in
	}
	in.Contacts = slices.Clone(s.contacts)
	in.Lent = in.Lent || s.contacts != nil
	in.Contact = nil
	if i := slices.IndexFunc(in.Contacts, func(c protocol.PairingContactView) bool { return c.IdentityKey == in.Key }); i >= 0 {
		in.Contact = &in.Contacts[i]
	}
	return in
}

// fillInbox keeps a good check_inbox, all of it: a machine it no longer
// lists has nothing kept. A failed one is lent the machine's last good
// conversation only under the same pairing.
func (s *Session) fillInbox(in PeerInputs) PeerInputs {
	if !in.failedRead("check_inbox") {
		s.inbox = map[string]keptInbox{}
		for _, c := range in.Inboxes {
			if epoch, ok := pairedEpoch(in.Contacts, c.Contact); ok {
				s.inbox[c.Contact] = keptInbox{epoch: epoch, conv: c}
			}
		}
		return in
	}
	kept, ok := s.inbox[in.Key]
	if epoch, paired := pairedEpoch(in.Contacts, in.Key); ok && paired && epoch == kept.epoch {
		conv := kept.conv
		in.Inbox, in.Lent = &conv, true
	}
	return in
}

// pairedEpoch is the pairing epoch of key's contact, while it is paired.
func pairedEpoch(contacts []protocol.PairingContactView, key string) (int64, bool) {
	for _, c := range contacts {
		if c.IdentityKey == key && c.UnpairedAt == nil {
			return c.PairingEpoch, true
		}
	}
	return 0, false
}

// keptKeysFor keeps a good person_keys read for the pairing shown and
// answers the last good one for that pairing, or nil.
func (s *Session) keptKeysFor(in PeerInputs) *keysRead {
	s.mu.Lock()
	defer s.mu.Unlock()
	epoch, paired := pairedEpoch(in.Contacts, in.Key)
	if !paired {
		delete(s.keys, in.Key)
		return nil
	}
	if !in.failedRead("person_keys") && in.Keys != nil {
		var r keysRead
		if json.Unmarshal(in.Keys, &r) == nil && r.Pairing == epoch {
			if s.keys == nil {
				s.keys = map[string]keptKeys{}
			}
			s.keys[in.Key] = keptKeys{epoch: epoch, read: r}
		}
		return nil
	}
	if kept, ok := s.keys[in.Key]; ok && kept.epoch == epoch {
		r := kept.read
		return &r
	}
	return nil
}
