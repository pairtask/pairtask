package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #557: a pairing not confirmed on both sides yet has a dimmed tab after
// the live ones, saying what it waits on; it takes no message.
func TestPendingPairingTabWaitsForThemAfterTheLiveTabs(t *testing.T) {
	waiting := "sha256:" + strings.Repeat("b", 64)
	live := "sha256:" + strings.Repeat("c", 64)
	h := contactChatHarness(t, contactChatRow(waiting, "alice-laptop", false), contactChatRow(live, "bob-sandbox", true))
	views := contactChatViews(h)
	chatEqual(t, "two contact tabs", len(views), 2)
	chatEqual(t, "the live tab first", views[0].Contact, live)
	chatEqual(t, "the live tab isn't pending", views[0].Pending, false)
	chatEqual(t, "the pending tab last", views[1].Contact, waiting)
	chatEqual(t, "the pending tab is pending", views[1].Pending, true)
	chatEqual(t, "its label says what it waits on", views[1].Label, "⇄ alice-laptop · bbbb · waiting for them to accept")

	selectContact(h, waiting)
	screen := ansi.Strip(h.m.View().Content)
	for _, want := range []string{"waiting for them to accept · nothing is sent until they do", "No messages until they accept"} {
		v3Contains(t, screen, want)
	}
	v2Type(h, "must not leave")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "no send intent", h.m.State().Intent, nil)
	chatEqual(t, "no outgoing entry", len(h.m.State().Entries), 0)
}

// A request waiting on this side has a tab of its own before it is a
// contact: "your approval needed", and Enter accepts it by its full key.
func TestPendingRequestTabAcceptsWithEnter(t *testing.T) {
	asking := "sha256:" + strings.Repeat("d", 64)
	live := "sha256:" + strings.Repeat("c", 64)
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 120, Height: 30})
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	reply := contactChatReply(contactChatRow(live, "bob-sandbox", true))
	reply.PairingResult.Requests = []protocol.PairingRequestView{
		{IdentityKey: asking, Name: "carol-desktop", State: "pending_acceptance"},
		{IdentityKey: "sha256:" + strings.Repeat("e", 64), Name: "decided", State: "accepted"},
	}
	reply.PairingResult.RequestsTotal = 2
	h.reply(pairingChatRequest(h, "list"), reply)
	h.await(func() bool { return h.m.State().InFlight == 0 })

	views := contactChatViews(h)
	chatEqual(t, "the live contact and the waiting request; nothing for a decided one", len(views), 2)
	chatEqual(t, "the request tab last", views[1].Contact, asking)
	chatEqual(t, "its label", views[1].Label, "⇄ carol-desktop · dddd · your approval needed")
	chatEqual(t, "dimmed", views[1].Pending, true)

	selectContact(h, asking)
	screen := ansi.Strip(h.m.View().Content)
	for _, want := range []string{"asked to pair with yours", "your approval needed · Enter accepts · /pair reject declines", "Enter accepts this pairing"} {
		v3Contains(t, screen, want)
	}
	h.input(chatKey(tea.KeyEnter, 0))
	req := pairingChatRequest(h, "accept")
	chatEqual(t, "accepted by its full key", pairingChatFields(t, req)["pairing_target"], any(asking))
}

// selectContact moves the selection to the contact's tab.
func selectContact(h *chatHarness, key string) {
	h.t.Helper()
	for range len(h.m.State().Conversations) + 1 {
		for _, v := range h.m.State().Conversations {
			if v.Contact == key && v.Selected {
				return
			}
		}
		h.input(chatKey(tea.KeyTab, 0))
	}
	h.t.Fatalf("couldn't select %s", key)
}

// An unpaired machine that asked to pair again: its tab waits on this side,
// and its card says so, never that pairing again needs a fresh code.
func TestUnpairedMachineAskingAgainWaitsForApproval(t *testing.T) {
	key := "sha256:" + strings.Repeat("f", 64)
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 120, Height: 30})
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	unpaired := contactChatRow(key, "dave-laptop", true)
	at := time.Now().Add(-time.Hour)
	unpaired.UnpairedAt = &at
	reply := contactChatReply(unpaired)
	reply.PairingResult.Requests = []protocol.PairingRequestView{{IdentityKey: key, Name: "dave-laptop", State: "pending_acceptance", Kind: "repair", RepairsUnpairedAt: &at}}
	reply.PairingResult.RequestsTotal = 1
	h.reply(pairingChatRequest(h, "list"), reply)
	h.await(func() bool { return h.m.State().InFlight == 0 })

	views := contactChatViews(h)
	chatEqual(t, "one tab for the machine", len(views), 1)
	chatEqual(t, "it waits on this side", views[0].Label, "⇄ dave-laptop · ffff · your approval needed")
	selectContact(h, key)
	screen := ansi.Strip(h.m.View().Content)
	v3Contains(t, screen, "asked to pair with yours again")
	if strings.Contains(screen, "needs a fresh code") {
		t.Fatal("the card asks for a fresh code while the machine's request waits here")
	}
}

// A request tab, once the request is decided and a whole listing no longer
// has it, closes: the chat is back on All, with no unnamed tab left over.
func TestDecidedRequestTabCloses(t *testing.T) {
	asking := "sha256:" + strings.Repeat("d", 64)
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 120, Height: 30})
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	reply := contactChatReply()
	reply.PairingResult.Requests = []protocol.PairingRequestView{{IdentityKey: asking, Name: "carol-desktop", State: "pending_acceptance"}}
	reply.PairingResult.RequestsTotal = 1
	h.reply(pairingChatRequest(h, "list"), reply)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	selectContact(h, asking)

	v2Command(h, "/pair reject "+asking)
	rejected := contactChatReply()
	rejected.PairingResult.Requests = []protocol.PairingRequestView{{IdentityKey: asking, Name: "carol-desktop", State: "rejected"}}
	rejected.PairingResult.RequestsTotal = 1
	h.reply(pairingChatRequest(h, "reject"), rejected)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	chatEqual(t, "back on All", h.m.State().SelectedAll, true)
	chatEqual(t, "no tab left for the decided request", len(contactChatViews(h)), 0)
}
