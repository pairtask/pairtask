package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func waitingContact() protocol.PairingContactView {
	c := contactChatRow("sha256:"+strings.Repeat("a", 64), "remote", true)
	last, next := time.Now().Add(-20*time.Minute), time.Now().Add(40*time.Minute)
	c.State, c.Dials = protocol.LinkUnreachable, true
	c.Summary = &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{
		Dials: true, LastAttempt: &last, NextAt: &next, FailingSince: &last, Failures: 6, LastFailure: "timeout",
	}}
	return c
}

func TestContactRetryOnOpenBringsLongBackoffForwardOnce(t *testing.T) {
	c := waitingContact()
	h := contactChatHarness(t, c)
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "history and retry", h.m.State().InFlight, 2)
	v2Type(h, "unsent")
	for range 2 {
		req := h.take(protocol.TypeOperatorContact)
		chatEqual(t, "only the selected machine", req.ContactKey, c.IdentityKey)
		switch req.ContactOp {
		case protocol.ContactOpList:
			page := contactMessagesPage(c.IdentityKey)
			page.ContactPage.Sync = c.Summary.Sync
			h.reply(req, page)
		case protocol.ContactOpSync:
			before := c.Summary.Sync
			before.Contact, before.Requested = c.IdentityKey, true
			h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactSync: &before})
		default:
			t.Fatalf("unexpected operation on opening a conversation: %q", req.ContactOp)
		}
	}
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyTab, tea.ModShift))
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "no repeat on redraw or rapid reopen", h.m.State().InFlight, 0)
	chatEqual(t, "draft kept", h.m.State().Draft, "unsent")
}

func TestContactRetryOnOpenSkipsHealthyPausedPassiveAndSoonDue(t *testing.T) {
	for _, name := range []string{"live", "paused here", "paused there", "passive", "soon", "no schedule"} {
		t.Run(name, func(t *testing.T) {
			c := waitingContact()
			now := time.Now()
			switch name {
			case "live":
				c.Summary.Sync.Live = true
			case "paused here":
				c.PausedAt = &now
			case "paused there":
				c.State = protocol.LinkPaused
			case "passive":
				c.Summary.Sync.Dials = false
			case "soon":
				next := now.Add(30 * time.Second)
				c.Summary.Sync.NextAt = &next
			case "no schedule":
				c.Summary.Sync.NextAt = nil
			}
			h := contactChatHarness(t, c)
			h.input(chatKey(tea.KeyTab, 0))
			chatEqual(t, "history only", h.m.State().InFlight, 1)
			req := h.take(protocol.TypeOperatorContact)
			chatEqual(t, "read the thread", req.ContactOp, protocol.ContactOpList)
			h.reply(req, contactMessagesPage(c.IdentityKey))
		})
	}
}

func TestContactRetryPanelShowsScheduleAndManualCheck(t *testing.T) {
	c := waitingContact()
	h := contactChatHarness(t, c)
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), contactChatReply(c))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	frame := ansi.Strip(h.m.View().Content)
	v3Contains(t, frame, "retry at "+c.Summary.Sync.NextAt.Local().Format("15:04"))
	v3Contains(t, frame, "/pair check")
}

func TestContactRetryShowsLastKnownSharingWithoutGrantingAccess(t *testing.T) {
	c := waitingContact()
	c.IdentityKey, c.SpaceManaged = bobKey, true
	w := protocol.SpaceWorkspace{Workspace: bobKey, Name: "remote", Online: true, Agents: explicitlyMarkedSpaceAgents(t)}
	h := spaceChat(t, []protocol.PairingContactView{c}, []protocol.SpaceWorkspace{w}, nil)
	wideSpaceNav(h)
	side := canvasGoTo(h) // a machine's agents are Go to's (§3)
	for _, want := range []string{"sync cut", "last known", "at last sync", "sharing not confirmed"} {
		v3Contains(t, side, want)
	}
	v2Type(h, "@unshared@remote test")
	if h.m.State().Audience.Error == "" {
		t.Fatal("an old refusal was treated as permission to send")
	}
	chatEqual(t, "a roster read never dials a peer", h.m.State().InFlight, 0)
}
