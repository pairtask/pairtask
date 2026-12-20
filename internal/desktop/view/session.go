package view

import (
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
	inbox    map[string]Conversation
}

// fill keeps in's good reads and lends a failed one the last good read.
func (s *Session) fill(in PeerInputs) PeerInputs {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Self.Identity != "" && in.Self.Identity != s.identity {
		// Another identity: nothing kept carries over.
		s.identity, s.book, s.contacts, s.inbox = in.Self.Identity, nil, nil, nil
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

func (s *Session) fillContacts(in PeerInputs) PeerInputs {
	if !in.failedRead("pair_status") {
		s.contacts = slices.Clone(in.Contacts)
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

func (s *Session) fillInbox(in PeerInputs) PeerInputs {
	if s.inbox == nil {
		s.inbox = map[string]Conversation{}
	}
	if !in.failedRead("check_inbox") {
		if in.Inbox != nil {
			s.inbox[in.Key] = *in.Inbox
		}
		return in
	}
	if kept, ok := s.inbox[in.Key]; ok {
		in.Inbox, in.Lent = &kept, true
	}
	return in
}
