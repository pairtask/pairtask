package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// sealed is a room copy from a paired workspace as an adapter holds it:
// the relay's seal, the author's own in remote.origin, and the verdict.
func sealed() (msg Message, seal, author string) {
	seal, author = strings.Repeat("A", 1272), strings.Repeat("B", 1020)
	remote := &Remote{Contact: "sha256:" + strings.Repeat("1", 64), Label: "bob-sandbox", Sender: "builder", Origin: author}
	return Message{Type: TypeMsg, MessageID: "m1", From: "builder", Origin: OriginRemote, Seal: seal, Remote: remote,
		Verification: &Verification{State: "verified"}}, seal, author
}

// The copy a model reads has neither seal (#745).
func TestForModelDropsBothSeals(t *testing.T) {
	original, seal, author := sealed()
	copied := ForModel(original)
	if copied.Seal != "" || copied.Remote.Origin != "" {
		t.Fatalf("the model's copy has a seal: %q, the author's: %q", copied.Seal, copied.Remote.Origin)
	}
	full, _ := json.Marshal(original)
	short, _ := json.Marshal(copied)
	if saved := len(full) - len(short); saved < len(seal)+len(author) {
		t.Fatalf("the copy is only %d bytes shorter than the %d-byte original", saved, len(full))
	}
}

// The caller's message keeps both seals: its remote is copied, never changed.
func TestForModelKeepsTheCallersSeals(t *testing.T) {
	original, seal, author := sealed()
	ForModel(original)
	if original.Seal != seal || original.Remote.Origin != author {
		t.Fatal("the caller's message lost a seal")
	}
}

// The adapter's verdict and who sent the message travel with the copy.
func TestForModelKeepsTheVerdictAndTheSender(t *testing.T) {
	original, _, _ := sealed()
	copied := ForModel(original)
	if copied.Verification != original.Verification {
		t.Fatalf("the verdict didn't travel: %+v", copied.Verification)
	}
	want := *original.Remote
	want.Origin = ""
	if *copied.Remote != want {
		t.Fatalf("the copy's remote lost more than the seal: %+v", copied.Remote)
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
