package chat_test

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairedTabStyleAcceptanceRecipientsMatchLocalAudienceEmphasis(t *testing.T) {
	for _, draft := range []string{"", "@reviewer question"} {
		t.Run(draft, func(t *testing.T) {
			local := v3DisplayHarness(t, false)
			warning := v3StyleAt(t, v3AudienceRow(t, local), "to everyone")
			h, _ := recipientScopeHarness(t)
			h.input(tea.WindowSizeMsg{Width: 180, Height: 36})
			v2Type(h, draft)
			row := v3AudienceRow(t, h)
			who := "Office's operator"
			if draft != "" {
				who = "reviewer"
			}
			// Gold is only for everyone (§7): one recipient is ink.
			recipient := v3StyleAt(t, row, who)
			if recipient.Fg != nil && reflect.DeepEqual(recipient.Fg, warning.Fg) {
				t.Fatal("a single recipient reads as everyone")
			}
			quiet := v3StyleAt(t, row, "to ")
			if reflect.DeepEqual(quiet, recipient) {
				t.Fatal("\"to\" has the same emphasis as the recipient")
			}
			chatEqual(t, "styling never sends draft", h.m.State().InFlight, 0)
		})
	}
}

func TestPairedTabStyleAcceptanceHeldDraftKeepsErrorColour(t *testing.T) {
	local := v3DisplayHarness(t, false)
	v2Type(local, "@all @codex-1 blocked local draft")
	want := v3StyleAt(t, v3AudienceRow(t, local), "✗")
	h, _ := recipientScopeHarness(t)
	v2Type(h, "@local-only keep this draft")
	style := v3StyleAt(t, v3AudienceRow(t, h), "✗")
	if style.Fg == nil {
		t.Fatal("held paired draft lost its error colour")
	}
	v3ColorEqual(t, "held paired draft keeps local error colour", style.Fg, want.Fg)
	chatEqual(t, "error remains bold", style.Attrs&uv.AttrBold != 0, true)
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "held draft unchanged", h.m.State().Draft, "@local-only keep this draft")
	chatEqual(t, "held draft writes nothing", h.m.State().InFlight, 0)
}

func TestPairedTabStyleAcceptanceInactiveBandAndSelectionRemainDistinct(t *testing.T) {
	h, _ := recipientScopeHarness(t)
	h.input(tea.WindowSizeMsg{Width: 180, Height: 36})
	// Without the sidebar, Go to lists the machine by its state glyph and
	// plain name (the chat design, §3); only the highlighted row is a band.
	row := func() string {
		h.input(chatKey('g', tea.ModCtrl))
		defer h.input(chatKey(tea.KeyEscape, 0))
		return formattingRow(t, h, "● Office")
	}
	selected := v3StyleAt(t, row(), "Office")
	h.input(chatKey(tea.KeyTab, tea.ModShift))
	inactive := v3StyleAt(t, row(), "Office")
	chatEqual(t, "inactive paired tab is not faint", inactive.Attrs&uv.AttrFaint != 0, false)
	formattingSelectedStyle(t, "selected paired tab", selected)
	if reflect.DeepEqual(selected, inactive) {
		t.Fatal("paired background obscures selected tab")
	}
	chatEqual(t, "tab styling never sends", h.m.State().InFlight, 0)
}

func TestPairedTabStyleAcceptancePendingMarkMatchesLocalAndClearsAfterAck(t *testing.T) {
	local := v3DisplayHarness(t, false)
	localPending := v3StyleAt(t, gutterRow(t, local), gutterBar)
	h, _ := ackContactHarness(t, true, protocol.ContactAckSummary{Unacked: 1, AckUpto: 13}, ackContactRow(13, "needs_ack"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	pending := v3StyleAt(t, gutterRow(t, h), gutterBar)
	v3ColorEqual(t, "paired pending mark uses local pending colour", pending.Fg, localPending.Fg)
	chatEqual(t, "paired pending mark has local emphasis", pending.Attrs&uv.AttrBold, localPending.Attrs&uv.AttrBold)
	line := ansi.Strip(formattingRow(t, h, "MESSAGE 13"))
	chatEqual(t, "paired pending body uses local indentation", strings.Index(line, "MESSAGE 13"), 2)
	v2Command(h, "/ack #13")
	request := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "only explicit ack changes state", request.ContactOp, protocol.ContactOpAck)
	chatEqual(t, "ack retains real inbound identity", request.ContactAck[0], "in-13")
	ackContactReply(h, request, contactAckReply{count: 1, rows: []protocol.ContactMessageView{ackContactRow(13, "acked")}})
	// Acknowledged, the bar goes and nothing else marks it (§5).
	chatEqual(t, "acknowledged message loses its bar", strings.HasPrefix(formattingRow(t, h, "MESSAGE 13"), "▌"), false)
	chatEqual(t, "ack leaves body alignment unchanged", strings.Index(ansi.Strip(formattingRow(t, h, "MESSAGE 13")), "MESSAGE 13"), 2)
	chatEqual(t, "styling adds no follow-up mutation", h.m.State().InFlight, 0)
}

func TestPairedTabStyleAcceptanceMonochromeAndNarrowKeepMeaningWithoutMutation(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	h, _ := ackContactHarness(t, true, protocol.ContactAckSummary{Unacked: 1, AckUpto: 13}, ackContactRow(13, "needs_ack"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	for _, width := range []int{45, 60, 100} {
		h.input(tea.WindowSizeMsg{Width: width, Height: 36})
		v2FrameFits(t, h, width, 36)
		view := ansi.Strip(h.m.View().Content)
		v3Contains(t, view, "remote")
		v3Contains(t, view, gutterBar) // the bar means it without colour
		v3Contains(t, view, "MESSAGE 13")
		chatEqual(t, "render never queues human acknowledgment", len(h.m.State().QueuedAcks), 0)
		chatEqual(t, "render never mutates broker", h.m.State().InFlight, 0)
	}
}
