package chat

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestNavReviewHostedStrip(t *testing.T) {
	m := hostedModel()
	m.refreshDirectory()
	local, remote := roomKey("studio"), m.hostedTab(homeKey, "studio")
	labels := map[viewKey]string{}
	for _, it := range m.navItems() {
		if it.key != local && it.key != remote {
			continue
		}
		labels[it.key] = ansi.Strip(m.stripLabel(it))
		m.openNumbered(it.num)
		if m.conv.selected != it.key {
			t.Fatalf("jump %d got %+v want %+v", it.num, m.conv.selected, it.key)
		}
	}
	if len(labels) != 2 {
		t.Fatalf("missing studio room: %v", labels)
	}
	if labels[local] == labels[remote] {
		t.Errorf("local and hosted room both shown as %q", labels[local])
	}
}

func TestNavReviewUnsharedCachedAgent(t *testing.T) {
	m := hostedModel()
	m.contacts.thread(homeKey).directory = []string{"worker", "other"}
	w := protocol.SpaceWorkspace{Workspace: homeKey, Name: "home", Agents: []protocol.SpaceAgent{
		{Name: "worker", Reach: protocol.SpaceReachNo, Why: protocol.SpaceNotShared},
	}}
	items := m.hostItems(viewKey{}, protocol.SpacePerson{}, w, "home")
	var other bool
	for _, it := range items {
		if it.agent == "worker" {
			t.Errorf("unshared agent reappeared from directory, blocked=%q", it.blocked)
		}
		if it.agent == "other" {
			other = true
		}
	}
	if !other {
		t.Error("unrelated directory agent missing")
	}
}
