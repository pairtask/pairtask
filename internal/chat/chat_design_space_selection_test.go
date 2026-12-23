package chat

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatDesignSelectedSpaceSurvivesExpandedMachineRollup(t *testing.T) {
	m := hostedModel()
	m.width, m.height = 110, 18
	const spaceID = "0123456789abcdef0123456789abcdef"
	m.spaceTabs.tabs = []spaceTab{{pin: protocol.SpacePin{Space: spaceID, Name: "Engineering"}}}
	m.spaceTabs.rosterFor = spaceID
	owner := protocol.SpacePerson{Person: "another-person", Name: "Alex"}
	for i := 1; i <= 20; i++ {
		owner.Workspaces = append(owner.Workspaces, protocol.SpaceWorkspace{
			Workspace: fmt.Sprintf("sha256:%064x", i),
			Name:      fmt.Sprintf("offline-mac-%02d", i),
		})
	}
	m.spaceTabs.people = []protocol.SpacePerson{owner}
	m.conv.selected = spaceKey(spaceID)
	m.navRollup = true

	sidebar := ansi.Strip(strings.Join(m.sidebarLines(12), "\n"))
	if !strings.Contains(sidebar, "Engineering") {
		t.Fatalf("selected space scrolled out of its sidebar:\n%s", sidebar)
	}
}
