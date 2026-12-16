package protocol

import (
	"github.com/pairtask/pairtask/internal/signing"
	"testing"
)

func TestEveryoneBindsExactAudience(t *testing.T) {
	link := PeerLink{Contact: "from", Receiver: "to", To: []string{"worker"}, Operator: true}
	header := signing.Header{Workspace: link.Contact, Recipients: link.Recipients()}
	if !link.Binds(header) {
		t.Fatal("shared audience rejected")
	}
	link.Operator = false
	if link.Binds(header) {
		t.Fatal("operator could be stripped")
	}
	agentOnly := signing.Header{Workspace: link.Contact, Recipients: link.Recipients()}
	link.Operator = true
	if link.Binds(agentOnly) {
		t.Fatal("operator could be added")
	}
	link.To = []string{"other"}
	if link.Binds(header) {
		t.Fatal("agent could be replaced")
	}
}
