//go:build linux

package server

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAgentRoomMentionPreservesAttentionWithoutAssignment(t *testing.T) {
	f := roomFixture(t)
	sender, _ := roomPeer(f, "alpha-one", protocol.Version)
	tagged, _ := roomPeer(f, "alpha-two", protocol.Version)
	observer, _ := roomPeer(f, "observer", protocol.Version, "alpha")

	msg := roomScope("room-attention", "alpha")
	msg["mentions"] = []string{protocol.OperatorID, "alpha-two", protocol.OperatorID}
	roomRecipients(t, roomSend(sender, msg), "alpha-two", "observer", protocol.OperatorID)
	for _, peer := range []*sessionProbe{tagged, observer} {
		frame := peer.frame()
		operatorEqual(t, "real agent origin", frame.text("origin"), protocol.OriginAgent)
		requireMentions(t, frame, "alpha-two", protocol.OperatorID)
		operatorEqual(t, "attention grants no assignment", len(frame["assignment"]), 0)
	}

	page := historyRead(f, 0, 0, 16)
	if len(page.Entries) != 1 || !slices.Equal(page.Entries[0].Message.Mentions, []string{"alpha-two", protocol.OperatorID}) {
		t.Fatalf("stored post does not preserve canonical attention: %+v", page.Entries)
	}
	operatorEqual(t, "no automatic assignments", f.count("assignments"), 0)
	operatorEqual(t, "no automatic task claims", f.count("claims"), 0)
}

func TestAgentRoomMentionRefusesAnAgentOutsideTheRoom(t *testing.T) {
	f := roomFixture(t)
	sender, _ := roomPeer(f, "alpha-one", protocol.Version)
	roomPeer(f, "beta-one", protocol.Version)
	msg := roomScope("outside-room-attention", "alpha")
	msg["mentions"] = []string{"beta-one"}
	out := roomSend(sender, msg)
	operatorEqual(t, "tag outside the room is refused", out.text("code"), protocol.ErrInvalidMention)
	operatorEqual(t, "refused post is not persisted", f.count("messages"), 0)
}

func TestAgentRoomMentionRetryPreservesTheOriginalTargets(t *testing.T) {
	f := roomFixture(t)
	sender, _ := roomPeer(f, "alpha-one", protocol.Version)
	recipient, _ := roomPeer(f, "alpha-two", protocol.Version)
	msg := roomScope("room-attention-retry", "alpha")
	msg["mentions"] = []string{protocol.OperatorID, "alpha-two", protocol.OperatorID}
	roomRecipients(t, roomSend(sender, msg), "alpha-two", protocol.OperatorID)
	recipient.frame()

	roomChange(f, "remove", "alpha-two", "alpha")
	msg["mentions"] = []string{"alpha-two", protocol.OperatorID}
	retry := roomSend(sender, msg)
	operatorEqual(t, "same canonical tags replay after membership changes", retry.text("stage"), protocol.StageAccepted)
	operatorEqual(t, "same admitted message", sessionDecode[bool](t, retry, "repeated"), true)
	msg["mentions"] = []string{protocol.OperatorID}
	operatorEqual(t, "changed tags conflict with original admission", roomSend(sender, msg).text("code"), protocol.ErrDuplicateMessage)
	operatorEqual(t, "one stored post", f.count("messages"), 1)
}

func TestAgentRoomMentionDoesNotActOnText(t *testing.T) {
	f := roomFixture(t)
	sender, _ := roomPeer(f, "alpha-one", protocol.Version)
	recipient, _ := roomPeer(f, "alpha-two", protocol.Version)
	msg := roomScope("literal-room-text", "alpha")
	msg["payload"] = map[string]string{"text": "@operator @alpha-two are ordinary text here"}
	roomRecipients(t, roomSend(sender, msg), "alpha-two", protocol.OperatorID)
	operatorEqual(t, "no tag metadata inferred from text", len(recipient.frame()["mentions"]), 0)
}
