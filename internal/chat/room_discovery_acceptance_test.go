package chat

import (
	"slices"
	"strings"
	"testing"
)

// Even where the team-space actions are available, the main help and
// completion list should offer one room entry point.
func TestRoomsReplaceGroupVerbsInDiscovery(t *testing.T) {
	m := New(Options{})
	m.conv.selected = spaceKey("0123456789abcdef0123456789abcdef")
	names := m.commandCandidates("")
	help := strings.Join(m.helpRows(), "\n")
	if !slices.Contains(names, "rooms") || slices.Contains(names, "room") {
		t.Fatalf("the command picker offers one room entry, /rooms: %v", names)
	}
	if !strings.Contains(help, "/rooms") {
		t.Error("help does not mention /rooms")
	}
	for _, name := range []string{"groups", "host", "unhost", "ask", "withdraw", "admit", "decline"} {
		if slices.Contains(names, name) || slices.Contains(m.commandCandidates(argument(name)), name) {
			t.Errorf("picker offers deprecated /%s", name)
		}
		if strings.Contains(help, "/"+name+" ") {
			t.Errorf("help offers deprecated /%s", name)
		}
	}
}

func TestRoomsNoLongerAcceptRequestCommands(t *testing.T) {
	for _, line := range []string{"ask design @alpha", "withdraw design", "admit design home @alpha", "decline design home"} {
		verb := strings.Fields(line)[0]
		if c, _ := lookupCommand(argument(verb)); c.run != nil {
			t.Errorf("/%s still active", verb)
		}
		if roomsArg(argument(line)) == nil {
			t.Errorf("/rooms %s still active", line)
		}
	}
}
