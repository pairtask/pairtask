package chat_test

import (
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestSpaceNodeNamePickerAndAgentListAgree(t *testing.T) {
	h := twoMachines(t, "ChunFan's Mac", "Work  Mac (2)")
	requirePicks(t, h, "a1@ChunFans-Mac", "b1@Work-Mac-2", "operator@ChunFans-Mac")
	setDraft(h, "")
	v2Command(h, "/agents")
	screen := ansi.Strip(h.m.View().Content)
	v3Contains(t, screen, "@a1@ChunFans-Mac")
	v3Contains(t, screen, "@b1@Work-Mac-2")
}

func TestSpaceNodeNameTypedTagSendsToExactAgentAndMachine(t *testing.T) {
	h := twoMachines(t, "ChunFan's Mac", "Work  Mac (2)")
	setDraft(h, "@a1@ChunFans-Mac hello from the space")
	v3Contains(t, h.m.State().Hint, "ChunFan's Mac · aaaa: a1")
	h.input(chatKey(tea.KeyEnter, 0))
	req := takeSend(t, h)
	chatEqual(t, "machine", req.ContactKey, twinAKey)
	chatEqual(t, "only the intended agent", slices.Equal(req.ContactTo, []string{"a1"}), true)
	chatEqual(t, "text excludes tag", req.ContactText, "hello from the space")
	chatEqual(t, "message ID assigned", req.MessageID != "", true)
	now := time.Now()
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpSend, ContactKey: twinAKey,
		ContactMessage: &protocol.ContactMessageView{ID: req.MessageID, Contact: twinAKey, Direction: "out", Text: req.ContactText, To: []string{"a1"}, State: "delivered", DeliveredAt: &now, CreatedAt: now}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "sent draft cleared", h.m.State().Draft, "")
	v3Contains(t, ansi.Strip(h.m.View().Content), "hello from the space")
}

func TestSpaceNodeNameNormalizedClashCannotMisroute(t *testing.T) {
	h := twoMachines(t, "ChunFan's Mac", "ChunFans-Mac")
	requirePicks(t, h, "a1@aaaa", "b1@bbbb")
	setDraft(h, "@a1@ChunFans-Mac ambiguous")
	v3Contains(t, h.m.State().Hint, "more than one machine")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "ambiguous tag never sends", h.m.State().InFlight, 0)
}

func TestSpaceNodeNameNavUsesScopeForRosterOnlyHost(t *testing.T) {
	h := spaceChat(t, nil, []protocol.SpaceWorkspace{{Workspace: twinAKey, Name: "ChunFan's Mac", Online: true, Agents: []protocol.SpaceAgent{{Name: "space-builder"}}}}, nil)
	wideSpaceNav(h)
	canvasJumpTo(h, canvasJumpNumber(t, canvasSidebar(h), "space-builder"))
	chatEqual(t, "readable space address in draft", h.m.State().Draft, "@space-builder@ChunFans-Mac ")
	chatEqual(t, "jump does not send", h.m.State().Intent, nil)
}
