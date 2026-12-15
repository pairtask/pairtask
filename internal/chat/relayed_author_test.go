package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A relayed post's author always reads with a workspace: its own name,
// else the start of its key; never a bare "agent@".
func TestRelayedAuthorAlwaysNamesItsWorkspace(t *testing.T) {
	key := "sha256:" + "d4" + "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	for name, c := range map[string]struct {
		author messaging.RoomAuthor
		want   string
	}{
		"agent":           {messaging.RoomAuthor{Contact: key, Label: "lab", Agent: "tester"}, "tester@lab"},
		"agent, no name":  {messaging.RoomAuthor{Contact: key, Agent: "tester"}, "tester@" + protocol.ShortKey(key)},
		"person":          {messaging.RoomAuthor{Contact: key, Label: "lab"}, "lab (person)"},
		"person, no name": {messaging.RoomAuthor{Contact: key}, protocol.ShortKey(key) + " (person)"},
	} {
		if got := authorName(c.author); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
