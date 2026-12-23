package chat_test

import "testing"

// A room post from an agent on another machine names no conversation
// here: it shows in the room and in All, never as a local agent's tab (the
// design review of 2026-12-22, PR 1 captures).
func TestChatRemoteRoomSenderIsNoLocalAgent(t *testing.T) {
	row := designContactRow()
	row.From, row.ID = "elsewhere-agent", "remote-sender-post"
	h := designRoom(t, designRoomInbound(row))
	for _, c := range h.m.State().Conversations {
		if c.ID == "elsewhere-agent" {
			t.Fatalf("a remote room sender became a local conversation: %+v", c)
		}
	}
	v3Contains(t, canvasGoTo(h), "alpha")
}
