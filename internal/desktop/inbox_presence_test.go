package desktop

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// check_inbox carries what a peer said it is and who reads its inbox
// (#497), as the contact page has it, for the peer page to show.
func TestConversationCarriesThePeersPresence(t *testing.T) {
	p := &protocol.ContactPresence{Kind: "desktop", Readers: []string{"Claude Desktop"}, At: time.Unix(1700000000, 0), Current: true}
	var c Conversation
	c.inboxState(&protocol.ContactMessagePage{Presence: p})
	if c.Presence != p {
		t.Fatalf("presence %+v, want the page's", c.Presence)
	}
	c = Conversation{}
	c.inboxState(&protocol.ContactMessagePage{})
	if c.Presence != nil {
		t.Fatal("a page without presence gave the conversation one")
	}
}
