package main

import (
	"io"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestHostedLeavePreservesDesktopMembership(t *testing.T) {
	contact := "sha256:" + strings.Repeat("c", 64)
	s := newOperatorStub(t, func(m protocol.Message) protocol.Message {
		return protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: m.MessageID, RoomList: &protocol.RoomList{}}
	})
	body := `{"op":"leave","room":"studio","contact":"` + contact + `","pairing":7,"gen":9}`
	if err := runRooms([]string{"--dir", s.dir}, strings.NewReader(body), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	got := <-s.seen
	if !got.RoomPerson || got.RoomOp != protocol.RoomOpLeaveHosted || got.ContactKey != contact || got.Room != "studio" {
		t.Fatal("wrong hosted leave")
	}
	if got.ContactEpoch != 7 || got.RoomGen != 9 {
		t.Fatalf("membership %d/%d, want 7/9", got.ContactEpoch, got.RoomGen)
	}
}
