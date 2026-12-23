package chat_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Grouping follows what the reader is looking at, including whether the
// operator still owes an acknowledgment. It never groups across a day.
func TestChatDesignHeaderGroupingHonorsBoundaries(t *testing.T) {
	now := designAt()
	previous := now.AddDate(0, 0, -1)
	late := time.Date(previous.Year(), previous.Month(), previous.Day(), 23, 58, 0, 0, previous.Location())
	cases := []struct {
		stamp time.Time
		stage string
		reply bool
		head  bool
	}{
		{late, protocol.StageAgentAcknowledged, false, true},
		{late.Add(3 * time.Minute), protocol.StageAgentAcknowledged, false, true}, // new day
		{late.Add(5 * time.Minute), protocol.StageAgentAcknowledged, false, false},
		{late.Add(6 * time.Minute), protocol.StageAccepted, false, true}, // new ack state
		{late.Add(8 * time.Minute), protocol.StageAccepted, false, false},
		{late.Add(10 * time.Minute), protocol.StageAccepted, true, true},  // reply
		{late.Add(16 * time.Minute), protocol.StageAccepted, false, true}, // more than 5 min
	}
	var entries []protocol.HistoryEntry
	for i, c := range cases {
		row := designContactRow()
		row.ID, row.Seq, row.CreatedAt = fmt.Sprint("group-", i), uint64(61710+i), c.stamp
		row.Text = fmt.Sprint("DESIGNGROUP-", i)
		entry := designRoomInbound(row)
		entry.OperatorStage = c.stage
		if c.reply {
			entry.Message.InReplyTo = "unloaded-private-parent"
		}
		entries = append([]protocol.HistoryEntry{entry}, entries...)
	}
	h := designRoom(t, entries...)
	h.input(tea.WindowSizeMsg{Width: 100, Height: 54})
	frame := ansi.Strip(h.m.View().Content)
	lines := strings.Split(frame, "\n")
	for i, c := range cases {
		at := contactLayoutLine(t, frame, fmt.Sprint("DESIGNGROUP-", i))
		before := at - 1
		if c.reply {
			reply := strings.TrimSpace(strings.TrimPrefix(lines[before], "▌"))
			if reply != "↳ an earlier message" {
				t.Errorf("missing reply parent preview = %q", reply)
			}
			before--
		}
		if before < 0 {
			t.Fatalf("no space for header at row %d", at)
		}
		header := strings.Contains(lines[before], "builder")
		if header != c.head {
			t.Errorf("message %d header present = %t, want %t; preceding row %q", i, header, c.head, lines[before])
		}
	}
	if strings.Contains(frame, "unloaded-private-parent") {
		t.Error("unloaded parent's internal ID leaked into the preview")
	}
	if !strings.Contains(frame, "Yesterday") {
		t.Error("missing the older day's label")
	}
}

func TestChatDesignMessageNumberAppearsOnlyWhenUsingIt(t *testing.T) {
	row := designContactRow()
	row.Text = "MESSAGENUM unique message"
	h := designRoom(t, designRoomInbound(row))
	if got := ansi.Strip(h.m.View().Content); strings.Contains(got, "#61701") {
		t.Error("message number shown while reading")
	}
	h.input(chatKey('k', tea.ModCtrl))
	v2Type(h, "ack ")
	cmd := h.m.State().CommandLine
	if cmd == nil || !strings.HasPrefix(cmd.Text, "ack") {
		t.Fatal("expected the typed ack command")
	}
	if got := ansi.Strip(h.m.View().Content); !strings.Contains(got, "#61701") {
		t.Error("ack command hides the reference it takes")
	}
	h.input(chatKey(tea.KeyEscape, 0))
	if cmd := h.m.State().CommandLine; cmd != nil {
		if got := ansi.Strip(h.m.View().Content); !strings.Contains(got, "#61701") {
			t.Error("closing only the picker hides the still-active command's number")
		}
		h.input(chatKey(tea.KeyEscape, 0))
	}
	if h.m.State().CommandLine != nil {
		t.Fatal("Esc did not leave command mode after dismissing the picker")
	}
	if got := ansi.Strip(h.m.View().Content); strings.Contains(got, "#61701") {
		t.Error("message number still shown after leaving command mode")
	}
	if h.m.State().InFlight != 0 {
		t.Error("showing and hiding sequence numbers sent an acknowledgment")
	}
}
