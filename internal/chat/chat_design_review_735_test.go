package chat_test

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatDesignReviewChangeOfAddressedAgentKeepsHeader(t *testing.T) {
	old := designSent(61740, "REVIEWTAG builder body")
	newer := designSent(61741, "REVIEWTAG reviewer body")
	old.Message.Mentions = []string{"builder"}
	newer.Message.Mentions = []string{"reviewer"}
	minute := newer.Message.TS.Add(time.Minute)
	newer.Message.TS = &minute
	h := designRoom(t, newer, old)
	lines := strings.Split(ansi.Strip(h.m.View().Content), "\n")
	for _, tc := range []struct{ marker, who string }{
		{"REVIEWTAG builder body", "builder"}, {"REVIEWTAG reviewer body", "reviewer"},
	} {
		i := contactLayoutLine(t, strings.Join(lines, "\n"), tc.marker)
		if i < 1 || (!strings.Contains(lines[i-1], "→ "+tc.who) && !strings.Contains(lines[i-1], "→ @"+tc.who)) {
			t.Errorf("%s lost its audience, preceding row %q", tc.marker, lines[i-1])
		}
	}
}

func TestChatDesignReviewPeerReadDoesNotInventAgentAcks(t *testing.T) {
	at := designAt()
	row := protocol.ContactMessageView{ID: "read-owner", Contact: bobKey, Cursor: 1, Seq: 1, Direction: "out",
		Text: "TAGREAD operator and two agents", State: "read", CreatedAt: at, ReadAt: &at,
		ToOperator: true, To: []string{"builder", "reviewer"}, AgentAcks: []string{"builder"},
	}
	for _, view := range []struct {
		name string
		open func(*testing.T) *chatHarness
	}{
		{"machine", func(t *testing.T) *chatHarness { return contactLayoutHarness(t, row) }},
		{"space", func(t *testing.T) *chatHarness { return designSpace(t, row) }},
	} {
		t.Run(view.name, func(t *testing.T) {
			got := designAfter(t, view.open(t), row.Text)
			for _, clause := range strings.Split(got, " · ") {
				if strings.HasPrefix(clause, "seen by ") && strings.Contains(clause, "reviewer") {
					t.Errorf("reviewer has no acknowledgment, but status = %q", got)
				}
			}
			if !strings.Contains(got, "delivered to reviewer") {
				t.Errorf("reviewer's delivery is missing from %q", got)
			}
		})
	}
}

func TestChatDesignReviewLateBackgroundReplyRepaintsCachedRows(t *testing.T) {
	r := designContactRow()
	r.Text = "THEMECACHE " + string(rune(96)) + "run" + string(rune(96))
	for _, v := range []struct {
		name string
		open func(*testing.T) *chatHarness
	}{
		{"room", func(t *testing.T) *chatHarness { return designRoom(t, designRoomInbound(r)) }},
		{"machine", func(t *testing.T) *chatHarness { return contactLayoutHarness(t, r) }},
		{"space", func(t *testing.T) *chatHarness { return designSpace(t, r) }},
	} {
		t.Run(v.name, func(t *testing.T) {
			dark := designRoom(t)
			dark.input(tea.BackgroundColorMsg{Color: color.Black})
			h := v.open(t)
			h.input(tea.WindowSizeMsg{Width: 80, Height: 34})
			h.input(tea.BackgroundColorMsg{Color: color.Black})
			colors := func() (string, string) {
				raw := h.m.View().Content
				body := contactLayoutLine(t, raw, "THEMECACHE")
				lines := strings.Split(raw, "\n")
				return lines[body-1], lines[body]
			}
			head, body := colors()
			if !strings.Contains(head, "38;2;154;159;164") || !strings.Contains(body, "48;2;42;44;47") {
				t.Fatalf("bad dark precondition: %q %q", head, body)
			}
			h.input(tea.BackgroundColorMsg{Color: color.White})
			head, body = colors()
			if !strings.Contains(head, "38;2;100;105;111") || strings.Contains(head, "38;2;154;159;164") {
				t.Errorf("cached header retained dark colours: %q", head)
			}
			if !strings.Contains(body, "48;2;241;241;238") || strings.Contains(body, "48;2;42;44;47") {
				t.Errorf("cached code retained dark colours: %q", body)
			}
		})
	}
}
