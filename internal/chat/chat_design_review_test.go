package chat_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

const designBody = "**STYLESTART** marked text\n\n- STYLEROW next line"

func designAt() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 12, 34, 0, 0, now.Location())
}

func designPayload(text string) json.RawMessage {
	out, _ := json.Marshal(map[string]string{"text": text})
	return out
}

func designContactRow() protocol.ContactMessageView {
	at := designAt()
	return protocol.ContactMessageView{
		ID: "style-design-in", Contact: bobKey, Cursor: 1, Seq: 61701, CreatedAt: at,
		Direction: "in", State: "read", ReadAt: &at, AckState: "needs_ack", From: "builder", Text: designBody,
	}
}

func designRoom(t *testing.T, entries ...protocol.HistoryEntry) *chatHarness {
	t.Helper()
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 80, Height: 34})
	h.reply(h.take(protocol.TypeOperatorSnapshot), protocol.Message{
		Type: protocol.TypeOperatorSnapshot,
		Snapshot: &protocol.OperatorSnapshot{
			Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1},
			Rooms:     []protocol.RoomInfo{{ID: "alpha", Members: []string{"builder", "reviewer"}}}, RoomsTotal: 1,
		},
	})
	page := &protocol.HistoryPage{Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1}, Entries: entries}
	if len(entries) > 0 {
		page.UpperSeq = entries[0].Message.Seq
		page.NextBeforeSeq = entries[len(entries)-1].Message.Seq
	}
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(history, protocol.Message{Type: protocol.TypeOperatorHistory, History: page})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	roomChatOpen(h, "alpha")
	return h
}

func designRoomInbound(v protocol.ContactMessageView) protocol.HistoryEntry {
	return protocol.HistoryEntry{
		Message: protocol.Message{
			Type: protocol.TypeMsg, MessageID: v.ID, Seq: v.Seq, From: v.From, To: "*", Room: "alpha",
			Origin: protocol.OriginRemote, Remote: &protocol.Remote{Contact: v.Contact, Label: "bob-sandbox", Sender: v.From},
			TS: &v.CreatedAt, Payload: designPayload(v.Text), Durable: true, AckRequested: true,
		},
		Direction: "received", OperatorStage: protocol.StageAccepted,
	}
}

func designSpace(t *testing.T, rows ...protocol.ContactMessageView) *chatHarness {
	t.Helper()
	contact := spaceContact(bobKey, "bob-sandbox", true)
	workspace := protocol.SpaceWorkspace{Workspace: bobKey, Name: "bob-sandbox", Online: true}
	return spaceChat(t, []protocol.PairingContactView{contact}, []protocol.SpaceWorkspace{workspace},
		map[string][]protocol.ContactMessageView{bobKey: rows})
}

// Check the rendered pane, which is the common entry point even if the
// implementation keeps separate adapters for local and contact metadata.
func TestChatDesignEquivalentMessageRows(t *testing.T) {
	row := designContactRow()
	makeViews := []struct {
		name string
		open func(*testing.T) *chatHarness
	}{
		{"room", func(t *testing.T) *chatHarness { return designRoom(t, designRoomInbound(row)) }},
		{"machine", func(t *testing.T) *chatHarness {
			return workspaceIdentityHarness(t, contactChatRow(bobKey, "bob-sandbox", true), row)
		}},
		{"space", func(t *testing.T) *chatHarness { return designSpace(t, row) }},
	}
	var roomBodies []string
	for _, v := range makeViews {
		t.Run(v.name, func(t *testing.T) {
			body := designRenderedBody(t, v.open(t))
			if v.name == "room" {
				roomBodies = body
			} else if !slices.Equal(body, roomBodies) {
				t.Errorf("body rows differ from room:\n got %q\nwant %q", body, roomBodies)
			}
		})
	}
}

func designRenderedBody(t *testing.T, h *chatHarness) []string {
	t.Helper()
	h.input(tea.WindowSizeMsg{Width: 80, Height: 34})
	raw := h.m.View().Content
	if designHasFaint(raw) {
		t.Error("visible frame uses SGR faint")
	}
	if h.m.State().InFlight != 0 {
		t.Error("render initiated a request")
	}
	body := designReadMessageRows(t, ansi.Strip(raw))
	for _, width := range []int{80, 100, 110, 160} {
		h.input(tea.WindowSizeMsg{Width: width, Height: 34})
		v2FrameFits(t, h, width, 34)
	}
	return body
}

func designReadMessageRows(t *testing.T, frame string) []string {
	t.Helper()
	lines := strings.Split(frame, "\n")
	first := contactLayoutLine(t, frame, "STYLESTART")
	last := contactLayoutLine(t, frame, "STYLEROW")
	if first == 0 || last <= first {
		t.Fatalf("message rows missing or out of order:\n%s", frame)
	}
	designCheckMessageHead(t, lines[first-1])
	designCheckMessageGutter(t, lines[first-1:last+1])
	body := make([]string, 0, last-first+1)
	for _, line := range lines[first : last+1] {
		body = append(body, designStripGutter(line))
	}
	if strings.Contains(body[0], "**") {
		t.Errorf("body shows Markdown delimiters: %q", body[0])
	}
	return body
}

func designCheckMessageHead(t *testing.T, row string) {
	t.Helper()
	head := designStripGutter(row)
	if !strings.HasPrefix(head, "builder · bob-sandbox") || !strings.HasSuffix(head, "12:34") {
		t.Errorf("header = %q, want sender, machine and final timestamp", head)
	}
	for _, mark := range []string{"[remote]", "⇄"} {
		if strings.Contains(head, mark) {
			t.Errorf("header = %q, includes old marker %q", head, mark)
		}
	}
}

func designCheckMessageGutter(t *testing.T, lines []string) {
	t.Helper()
	for _, line := range lines {
		if designStripGutter(line) != "" && !strings.HasPrefix(line, "▌ ") {
			t.Errorf("awaiting operator ack but gutter missing on %q", line)
		}
	}
}

func designStripGutter(line string) string {
	return strings.TrimSpace(strings.TrimPrefix(line, "▌"))
}

var designSGR = regexp.MustCompile("\x1b\\[([0-9;:]*)m")

func designHasFaint(s string) bool {
	for _, match := range designSGR.FindAllStringSubmatch(s, -1) {
		if designFaintParameter(strings.Split(match[1], ";")) {
			return true
		}
	}
	return false
}

func designFaintParameter(fields []string) bool {
	for i := 0; i < len(fields); i++ {
		code, _ := strconv.Atoi(fields[i])
		if code == 2 {
			return true
		}
		i += designColourOperands(code, fields[i+1:])
	}
	return false
}

// A semicolon-form colour consumes additional parameters. A colon-form
// colour stays in one field, where strconv.Atoi ignores it.
func designColourOperands(code int, rest []string) int {
	if len(rest) == 0 {
		return 0
	}
	switch code {
	case 38, 48, 58:
		return designColourModeOperands(rest[0])
	default:
		return 0
	}
}

func designColourModeOperands(mode string) int {
	switch mode {
	case "2":
		return 4
	case "5":
		return 2
	default:
		return 0
	}
}

func designSent(seq uint64, text string, stages ...protocol.RecipientStage) protocol.HistoryEntry {
	at := designAt()
	return protocol.HistoryEntry{
		Message: protocol.Message{Type: protocol.TypeMsg, MessageID: fmt.Sprint("style-out-", seq), Seq: seq,
			From: protocol.OperatorID, To: "*", Room: "alpha", Origin: protocol.OriginOperator,
			TS: &at, Payload: designPayload(text), Durable: true},
		Direction: "sent", Recipients: stages,
	}
}

func designAfter(t *testing.T, h *chatHarness, marker string) string {
	t.Helper()
	h.input(tea.WindowSizeMsg{Width: 80, Height: 34})
	view := ansi.Strip(h.m.View().Content)
	lines := strings.Split(view, "\n")
	body := contactLayoutLine(t, view, marker)
	if body+1 >= len(lines) {
		t.Fatalf("no state row after %q", marker)
	}
	return strings.TrimSpace(lines[body+1])
}

func TestChatDesignPartialReceiptsUsePlainWords(t *testing.T) {
	builder := protocol.RecipientStage{AgentID: "builder", Stage: protocol.StageAgentAcknowledged}
	reviewer := protocol.RecipientStage{AgentID: "reviewer", Stage: protocol.StageAdapterReceived}
	const marker = "STYLESTATE partial receipt"
	const want = "seen by builder · delivered to reviewer"
	row := designContactRow()
	row.Direction, row.From, row.AckState, row.State = "out", "", "", "delivered"
	row.Text, row.To, row.AgentAcks, row.ReadAt = marker, []string{"builder", "reviewer"}, []string{"builder"}, nil
	for _, view := range []struct {
		name string
		open func(*testing.T) *chatHarness
	}{
		{"room", func(t *testing.T) *chatHarness { return designRoom(t, designSent(61702, marker, builder, reviewer)) }},
		{"machine", func(t *testing.T) *chatHarness { return contactLayoutHarness(t, row) }},
		{"space", func(t *testing.T) *chatHarness { return designSpace(t, row) }},
	} {
		t.Run(view.name, func(t *testing.T) {
			h := view.open(t)
			if got := designAfter(t, h, marker); got != want {
				t.Errorf("partial state = %q, want %q", got, want)
			}
		})
	}
}

func TestChatDesignDeliveryDoesNotImplySeen(t *testing.T) {
	delivered := protocol.RecipientStage{AgentID: "reviewer", Stage: protocol.StageAdapterReceived}
	const marker = "STYLESTATE delivered only"
	h := designRoom(t, designSent(61703, marker, delivered))
	if got := designAfter(t, h, marker); got != "delivered" && got != "delivered to reviewer" {
		t.Errorf("delivery-only state = %q", got)
	}
	row := designContactRow()
	row.Direction, row.From, row.AckState, row.State = "out", "", "", "refused"
	row.Text, row.To, row.RefusalReason, row.ReadAt = "STYLESTATE refused", []string{"reviewer"}, "not_shared", nil
	for _, view := range []struct {
		name string
		open func(*testing.T) *chatHarness
	}{
		{"machine", func(t *testing.T) *chatHarness { return contactLayoutHarness(t, row) }},
		{"space", func(t *testing.T) *chatHarness { return designSpace(t, row) }},
	} {
		t.Run(view.name, func(t *testing.T) {
			got := designAfter(t, view.open(t), row.Text)
			if !strings.HasPrefix(got, "not sent") || strings.Contains(got, "seen by") {
				t.Errorf("refused state = %q, want refusal without a read receipt", got)
			}
			if !strings.Contains(strings.ReplaceAll(got, "_", " "), "not shared") {
				t.Errorf("refused state = %q, want the refusal reason", got)
			}
		})
	}
}
