package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatDesignContactRecipientChangeKeepsHeader(t *testing.T) {
	first := designContactRow()
	first.Direction, first.State, first.AckState, first.From = "out", "delivered", "", ""
	first.ToOperator, first.To, first.Text = true, []string{"builder"}, "FIRSTCONTACT with operator and builder"
	second := first
	second.ID, second.Cursor, second.Seq = "contact-second", 2, first.Seq+1
	second.Text, second.To = "SECONDCONTACT with operator and reviewer", []string{"reviewer"}
	second.CreatedAt = first.CreatedAt.Add(time.Minute)
	for _, open := range []struct {
		name string
		view func(*testing.T) *chatHarness
	}{
		{"machine", func(t *testing.T) *chatHarness { return contactLayoutHarness(t, first, second) }},
		{"space", func(t *testing.T) *chatHarness { return designSpace(t, first, second) }},
	} {
		t.Run(open.name, func(t *testing.T) {
			frame := ansi.Strip(open.view(t).m.View().Content)
			lines := strings.Split(frame, "\n")
			i := contactLayoutLine(t, frame, "SECONDCONTACT")
			if i < 1 || !strings.Contains(lines[i-1], "you") {
				t.Errorf("different recipients shared a header, row above second message is %q", lines[i-1])
			}
		})
	}
}

func TestChatDesignDifferentAckStatesKeepHeader(t *testing.T) {
	first := designContactRow()
	first.AckState, first.Text = protocol.AckExpired, "FIRSTACK expired"
	second := first
	second.ID, second.Cursor, second.Seq = "contact-second", 2, first.Seq+1
	second.AckState, second.Text = protocol.AckDone, "SECONDACK confirmed"
	second.CreatedAt = first.CreatedAt.Add(time.Minute)
	frame := ansi.Strip(contactLayoutHarness(t, first, second).m.View().Content)
	lines := strings.Split(frame, "\n")
	i := contactLayoutLine(t, frame, "SECONDACK")
	if i < 1 || !strings.Contains(lines[i-1], "builder") {
		t.Errorf("different acknowledgment states shared a header, row above second message is %q", lines[i-1])
	}
}
