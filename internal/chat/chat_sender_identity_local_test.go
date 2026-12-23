package chat_test

import (
	"image/color"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatSenderHueIdentityAcrossRoomsAndPicker(t *testing.T) {
	names := []string{"builder", "designer", "reporter", "reviewer", "tester", "writer"}
	otherAgents := []string{"alpha-admin", "coordinator", "observer", "zz-publisher"}
	fixture := roomSenderFixture{senders: names, roster: append(slices.Clone(names), otherAgents...)}
	dark := checkSenderHueIdentity(t, color.Black, fixture)
	light := checkSenderHueIdentity(t, color.White, fixture)
	for _, name := range names {
		chatEqual(t, name+" adopts the light palette", light[name] == dark[name], false)
	}
}

func checkSenderHueIdentity(t *testing.T, bg color.Color, fixture roomSenderFixture) map[string]color.Color {
	t.Helper()
	names := fixture.senders
	h := fixture.open(t, bg)
	roomChatOpen(h, "alpha")
	colors := distinctRoomSenderColors(t, h, names)
	for _, name := range names {
		checkSenderLegend(t, h, name, colors[name])
	}
	h.input(chatKey('g', tea.ModCtrl))
	for _, name := range names {
		checkSenderLegend(t, h, name, colors[name])
	}
	h.input(chatKey(tea.KeyEscape, 0))
	roomChatOpen(h, "beta")
	checkSenderLegend(t, h, "writer", senderStyleIn(t, h, "beta-body-writer", "writer").Fg)
	roomChatOpen(h, "alpha")
	v3ColorEqual(t, "return to alpha restores writer's slot", senderStyleIn(t, h, "alpha-body-writer", "writer").Fg, colors["writer"])

	fixture.roster = slices.Clone(fixture.roster)
	slices.Reverse(fixture.roster)
	reopened := fixture.open(t, bg)
	roomChatOpen(reopened, "alpha")
	for _, name := range names {
		v3ColorEqual(t, "reopen "+name, senderStyleIn(t, reopened, "alpha-body-"+name, name).Fg, colors[name])
	}
	return colors
}

func distinctRoomSenderColors(t *testing.T, h *chatHarness, names []string) map[string]color.Color {
	t.Helper()
	seen := map[color.Color]string{}
	colors := map[string]color.Color{}
	for _, name := range names {
		style := senderStyleIn(t, h, "alpha-body-"+name, name)
		chatEqual(t, name+" has a hue", style.Fg != nil, true)
		chatEqual(t, name+" is bold", style.Attrs&uv.AttrBold != 0, true)
		chatEqual(t, name+" shares its hue with", seen[style.Fg], "")
		seen[style.Fg], colors[name] = name, style.Fg
	}
	return colors
}

type roomSenderFixture struct {
	senders []string
	roster  []string
}

func (fixture roomSenderFixture) open(t *testing.T, bg color.Color) *chatHarness {
	t.Helper()
	names := fixture.senders
	h := newChatHarnessWith(t, chat.DefaultBounds(), protocol.SessionCapabilities, func(o *chat.Options) { o.Sidebar = true })
	h.input(tea.WindowSizeMsg{Width: 150, Height: 45})
	h.input(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	h.input(tea.BackgroundColorMsg{Color: bg})
	agents := make([]protocol.AgentPresence, 0, len(fixture.roster))
	for _, name := range fixture.roster {
		agents = append(agents, protocol.AgentPresence{AgentID: name, ProtocolVersion: protocol.Version})
	}
	// Writer is still in the transcript after leaving alpha.
	rooms := []protocol.RoomInfo{{ID: "alpha", Members: names[:len(names)-1]}, {ID: "beta", Members: []string{"writer"}}}
	h.reply(h.take(protocol.TypeOperatorSnapshot), protocol.Message{Type: protocol.TypeOperatorSnapshot, Snapshot: &protocol.OperatorSnapshot{
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1}, Agents: agents, AgentsTotal: len(agents), Rooms: rooms, RoomsTotal: len(rooms),
	}})
	messages := []protocol.Message{senderColorMessage("beta", "writer", uint64(len(names)+1))}
	for i, name := range names {
		messages = append(messages, senderColorMessage("alpha", name, uint64(len(names)-i)))
	}
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory(messages...))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

func senderColorMessage(room, name string, seq uint64) protocol.Message {
	msg := chatIncoming(room+"-body-"+name, seq)
	msg.From, msg.Room, msg.To = name, room, protocol.Broadcast
	return msg
}

func senderStyleIn(t *testing.T, h *chatHarness, body, name string) uv.Style {
	t.Helper()
	frame := h.m.View().Content
	lines := strings.Split(frame, "\n")
	idx := contactLayoutLine(t, frame, body)
	if idx == 0 {
		t.Fatalf("no heading before %s", body)
	}
	row := lines[idx-1]
	if _, right, ok := strings.Cut(row, "│"); ok {
		row = right
	}
	return v3StyleAt(t, row, name)
}

func checkSenderLegend(t *testing.T, h *chatHarness, name string, want color.Color) {
	t.Helper()
	for _, row := range strings.Split(h.m.View().Content, "\n") {
		left, _, ok := strings.Cut(row, "│")
		if ok && strings.Contains(ansi.Strip(left), name) {
			style := v3StyleAt(t, left, name)
			v3ColorEqual(t, "legend for "+name, style.Fg, want)
			chatEqual(t, name+" legend uses regular weight", style.Attrs&uv.AttrBold == 0, true)
			return
		}
	}
	t.Fatalf("missing legend entry %q", name)
}
