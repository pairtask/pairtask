package view

import (
	"encoding/json"
	"maps"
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
	members  map[string]json.RawMessage // each space's last good pairbook_members
	agents   json.RawMessage            // the last good agents_status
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
	if in.Unbound || in.Self.Identity != s.identity {
		// Another identity, or one the reads can't settle: nothing kept
		// carries over, and an unbound read keeps nothing for later.
		s.identity, s.book, s.contacts, s.inbox, s.keys, s.members, s.agents = in.Self.Identity, nil, nil, nil, nil, nil, nil
	}
	if in.Unbound {
		s.identity = ""
		return in
	}
	in = s.fillBook(in)
	in = s.fillContacts(in)
	in = s.fillAgents(in)
	return s.fillInbox(in)
}

// fillAgents keeps a good agents_status; a failed one is lent the last, as
// the window keeps the agents it last read.
func (s *Session) fillAgents(in PeerInputs) PeerInputs {
	if in.Agents != nil {
		s.agents = in.Agents
	} else if in.failedRead("agents_status") {
		in.Agents = s.agents
	}
	return in
}

func (s *Session) fillBook(in PeerInputs) PeerInputs {
	if in.Book.Failed {
		if s.book != nil {
			kept := *s.book
			kept.Failed = true
			in.Book = kept
		}
		return in
	}
	in.Book = s.fillMembers(in.Book, in.failedRead("pairbook_members"))
	b := in.Book
	s.book = &b
	return in
}

// fillMembers keeps each space's good members read; a space whose read
// failed is lent its last good one, marked stale. A space no longer
// pinned keeps nothing.
func (s *Session) fillMembers(b Book, failed bool) Book {
	kept := map[string]json.RawMessage{}
	members := map[string]json.RawMessage{}
	for _, pin := range b.Spaces {
		got, ok := b.Members[pin.Space]
		if ok && !failed {
			kept[pin.Space], members[pin.Space] = got, got
			continue
		}
		if last, had := s.members[pin.Space]; had {
			kept[pin.Space], members[pin.Space] = last, last
			b.Stale = staleSpace(b.Stale, pin.Space)
		}
	}
	s.members, b.Members = kept, members
	return b
}

func staleSpace(stale map[string]bool, space string) map[string]bool {
	if stale == nil {
		stale = map[string]bool{}
	}
	stale[space] = true
	return stale
}

// fillContacts keeps a good pair_status, dropping every kept conversation
// whose pairing it no longer has, whichever machine is shown; a failed one
// is lent the last good read.
func (s *Session) fillContacts(in PeerInputs) PeerInputs {
	if !in.failedRead("pair_status") {
		s.contacts = slices.Clone(in.Contacts)
		s.forgetOtherPairings(in.Contacts)
		return in
	}
	in.Contacts = slices.Clone(s.contacts)
	in.Lent = in.Lent || s.contacts != nil
	in.Contact = contactOf(in.Contacts, in.Key)
	return in
}

// forgetOtherPairings drops every kept read whose machine contacts no
// longer has paired, or has under another epoch.
func (s *Session) forgetOtherPairings(contacts []protocol.PairingContactView) {
	same := func(key string, epoch int64) bool {
		now, ok := pairedEpoch(contacts, key)
		return ok && now == epoch
	}
	maps.DeleteFunc(s.inbox, func(key string, kept keptInbox) bool { return !same(key, kept.epoch) })
	maps.DeleteFunc(s.keys, func(key string, kept keptKeys) bool { return !same(key, kept.epoch) })
}

// contactOf is key's contact in contacts, nil for none.
func contactOf(contacts []protocol.PairingContactView, key string) *protocol.PairingContactView {
	if i := slices.IndexFunc(contacts, func(c protocol.PairingContactView) bool { return c.IdentityKey == key }); i >= 0 {
		return &contacts[i]
	}
	return nil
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
	if kept, ok := s.inbox[in.Key]; ok && s.samePairing(in, kept.epoch) {
		conv := kept.conv
		in.Inbox, in.Lent = &conv, true
	}
	return in
}

// samePairing: in's machine is paired now under epoch.
func (s *Session) samePairing(in PeerInputs, epoch int64) bool {
	now, paired := pairedEpoch(in.Contacts, in.Key)
	return paired && now == epoch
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
	if in.Unbound {
		return nil
	}
	epoch, paired := pairedEpoch(in.Contacts, in.Key)
	if !paired {
		delete(s.keys, in.Key)
		return nil
	}
	if !in.failedRead("person_keys") {
		s.keepKeys(in, epoch)
		return nil
	}
	if kept, ok := s.keys[in.Key]; ok && kept.epoch == epoch {
		r := kept.read
		return &r
	}
	return nil
}

// keysFor is a person_keys read, when it is one for that pairing.
func keysFor(raw json.RawMessage, epoch int64) (keysRead, bool) {
	var r keysRead
	if raw == nil || json.Unmarshal(raw, &r) != nil {
		return r, false
	}
	return r, r.Pairing == epoch
}

// keepKeys keeps a person_keys read made for the pairing shown.
func (s *Session) keepKeys(in PeerInputs, epoch int64) {
	r, ok := keysFor(in.Keys, epoch)
	if !ok {
		return
	}
	if s.keys == nil {
		s.keys = map[string]keptKeys{}
	}
	s.keys[in.Key] = keptKeys{epoch: epoch, read: r}
}
