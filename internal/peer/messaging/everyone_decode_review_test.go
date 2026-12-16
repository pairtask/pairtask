package messaging

import (
	"strings"
	"testing"
	"time"
)

func TestEveryoneVersionOnNestedFrames(t *testing.T) {
	for name, frame := range sharedReviewFrames(t) {
		t.Run(name, func(t *testing.T) { checkSharedFrameVersions(t, frame) })
	}
}

func sharedReviewFrames(t *testing.T) map[string][]byte {
	t.Helper()
	m := Message{ID: "both", N: 1, CreatedAt: time.Now().UTC(), Text: "hello", To: []string{"worker"}, Operator: true}
	routed, err := EncodeRouted(m)
	if err != nil {
		t.Fatal(err)
	}
	m.Files = []FileRef{{Path: "notes", Size: 1, SHA256: strings.Repeat("a", 64)}}
	refs, err := EncodeRefs(m)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := EncodeSealed(refs, []byte("opaque"))
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"plain": routed, "files": refs, "sealed-files": sealed}
}

func checkSharedFrameVersions(t *testing.T, frame []byte) {
	t.Helper()
	kind, err := Kind(frame)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = (Session{Version: 19}).decodeMessage(kind, frame); err == nil {
		t.Fatal("v19 accepted shared frame")
	}
	got, err := (Session{Version: 20}).decodeMessage(kind, frame)
	if err != nil || !got.Operator {
		t.Fatalf("v20 lost operator: %v", err)
	}
}
