package store

import (
	"bytes"
	"testing"
)

func TestReviewLegacyRoomFingerprint(t *testing.T) {
	p := RoomPost{Contact: "guest", Room: "studio", Text: "test", InReplyTo: "parent", Epoch: 3}
	old := operationFingerprint("room post", "guest", "studio", "test", "parent", "3")
	if !bytes.Equal(old, p.fingerprint()) {
		t.Fatal("pre-upgrade operation ID no longer replays")
	}
	p.Gen = 1
	first := p.fingerprint()
	p.Gen = 2
	if bytes.Equal(old, first) || bytes.Equal(first, p.fingerprint()) {
		t.Fatal("membership absent from fingerprint")
	}
}
