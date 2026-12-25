package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// The copy a model reads has neither seal; the caller's message keeps
// both, and the adapter's verdict travels with the copy (#745).
func TestForModelDropsBothSealsAndKeepsTheCallersCopy(t *testing.T) {
	seal, author := strings.Repeat("A", 1272), strings.Repeat("B", 1020)
	original := Message{Type: TypeMsg, MessageID: "m1", From: "builder", Origin: OriginRemote, Seal: seal,
		Remote:       &Remote{Contact: "sha256:" + strings.Repeat("1", 64), Label: "bob-sandbox", Sender: "builder", Origin: author},
		Verification: &Verification{State: "verified"}}
	copied := ForModel(original)
	if copied.Seal != "" || copied.Remote.Origin != "" {
		t.Fatalf("the model's copy has a seal: %q, the author's: %q", copied.Seal, copied.Remote.Origin)
	}
	if original.Seal != seal || original.Remote.Origin != author {
		t.Fatal("the caller's message lost a seal")
	}
	if copied.Verification == nil || copied.Verification.State != "verified" {
		t.Fatalf("the verdict didn't travel: %+v", copied.Verification)
	}
	if copied.Remote.Label != "bob-sandbox" || copied.Remote.Sender != "builder" || copied.Remote.Contact != original.Remote.Contact {
		t.Fatalf("the copy's remote lost more than the seal: %+v", copied.Remote)
	}
	full, _ := json.Marshal(original)
	short, _ := json.Marshal(copied)
	if saved := len(full) - len(short); saved < len(seal)+len(author) {
		t.Fatalf("the copy is only %d bytes shorter than the %d-byte original", saved, len(full))
	}
}

// A frame with nothing to drop is returned as it is, its remote not copied.
func TestForModelLeavesAnUnsealedFrameAlone(t *testing.T) {
	remote := &Remote{Contact: "c", Label: "desk"}
	msg := Message{Type: TypeMsg, MessageID: "m2", Remote: remote}
	if got := ForModel(msg); got.Remote != remote || got.Seal != "" {
		t.Fatalf("an unsealed frame changed: %+v", got)
	}
}
