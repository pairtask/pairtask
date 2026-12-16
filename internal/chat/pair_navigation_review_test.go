package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairReviewBrokerLinkTone(t *testing.T) {
	m := reviewPairModel(120)
	c := &m.pairing.snapshot.Contacts[0]
	key := contactKey(c.IdentityKey)
	for _, tc := range []struct {
		name, state  string
		sync         protocol.ContactSyncView
		glyph, label string
	}{
		{"live", protocol.LinkConnected, protocol.ContactSyncView{Live: true}, "●", ""},
		{"unseen", protocol.LinkConnected, protocol.ContactSyncView{}, "○", "not seen"},
		// hub.pairedState sets LinkUnreachable whenever failingNow reports this combination.
		{"failed", protocol.LinkUnreachable, protocol.ContactSyncView{LastFailure: "closed", Failures: 13}, "◐", "sync cut"},
		{"legacy", protocol.LinkUnreachable, protocol.ContactSyncView{}, "◐", "away"},
		{"unpaired", protocol.LinkUnpaired, protocol.ContactSyncView{}, "○", "unpaired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.State = tc.state
			c.Summary.Sync = tc.sync
			tone, label := m.contactTone(key, *c)
			if toneGlyph(tone) != tc.glyph || label != tc.label {
				t.Errorf("nav %s %q, want %s %q", toneGlyph(tone), label, tc.glyph, tc.label)
			}
		})
	}
}

func TestPairReviewDistinctPeopleWithSameName(t *testing.T) {
	m := reviewPairModel(120)
	s := m.pairing.snapshot
	s.SelfIdentity = "self-workspace"
	c := s.Contacts[0]
	m.spaceTabs.people = []protocol.SpacePerson{
		{Person: "person-1", Name: "Alex", Workspaces: []protocol.SpaceWorkspace{{Workspace: s.SelfIdentity}}},
		{Person: "person-2", Name: "Alex", Workspaces: []protocol.SpaceWorkspace{{Workspace: c.IdentityKey}}},
	}
	if got := m.ownerOf(c); got != "Alex" {
		t.Errorf("different person with same display name shown as %q", got)
	}
	m.spaceTabs.people = m.spaceTabs.people[:1]
	me := &m.spaceTabs.people[0]
	me.Workspaces = append(me.Workspaces, protocol.SpaceWorkspace{Workspace: c.IdentityKey})
	if got := m.ownerOf(c); got != "you" {
		t.Errorf("same roster person shown as %q", got)
	}
}
