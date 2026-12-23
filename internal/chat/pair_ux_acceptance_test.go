package chat_test

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
	"strings"
	"testing"
)

func pairUXRequests(h *chatHarness, requests []protocol.PairingRequestView, partial bool) {
	h.t.Helper()
	v2Command(h, "/pair status")
	req := pairingChatRequest(h, "status")
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorPairingResult, PairingResult: &protocol.PairingSnapshot{Requests: requests, RequestsTotal: len(requests), RequestsTruncated: partial}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
}

func TestPairUXAcceptanceVerbsAndPendingRequestRows(t *testing.T) {
	h := pairingChatHarness(t, true)
	first := "sha256:" + strings.Repeat("a", 64)
	second := "sha256:" + strings.Repeat("b", 64)
	pairUXRequests(h, []protocol.PairingRequestView{
		{IdentityKey: first, Name: "Home Mac", State: "pending_acceptance"},
		{IdentityKey: second, State: "pending_acceptance"},
		{IdentityKey: "sha256:" + strings.Repeat("c", 64), Name: "already accepted", State: "accepted"},
	}, false)
	commandCompleteLine(h, "pair ")
	commandCompleteItems(t, h, []string{"open", "find", "status", "cancel", "accept", "reject", "redeem", "settle"})
	h.input(chatKey(tea.KeyEscape, 0))
	h.input(chatKey(tea.KeyEscape, 0))
	commandCompleteLine(h, "pair accept ")
	commandCompleteItems(t, h, []string{strings.Repeat("a", 12), strings.Repeat("b", 12)})
	view := ansi.Strip(h.m.View().Content)
	v3Contains(t, view, "Home Mac")
	v3Contains(t, view, "no name given")
	chatEqual(t, "suggestions do not send", h.m.State().InFlight, 0)
	h.input(chatKey(tea.KeyDown, 0))
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "selected key is visible before decision", h.m.State().CommandLine.Text, "pair accept "+strings.Repeat("b", 12)+" ")
	chatEqual(t, "Tab only completes", h.m.State().InFlight, 0)
	h.input(chatKey(tea.KeyEnter, 0))
	req := pairingChatRequest(h, "accept")
	chatEqual(t, "wire uses full selected identity", req.PairingTarget, second)
}

func TestPairUXAcceptanceNarrowHintsNeverEchoRedeemArguments(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"pair ac", "/pair accept KEY"}, {"pair reject ", "/pair reject KEY"},
		{"pair settle ", "/pair settle [OPERATION_ID]"},
		{"pair redeem 100.64.0.2:7445 739281 MyMac", "NAME is how this workspace shows on theirs"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			h := pairingChatHarness(t, true)
			commandCompleteLine(h, tc.line)
			hint := h.m.State().Hint
			v3Contains(t, hint, tc.want)
			for _, secret := range []string{"739281", "100.64.0.2", "MyMac"} {
				if strings.Contains(hint, secret) {
					t.Fatalf("hint echoed argument: %q", hint)
				}
			}
			if strings.Contains(tc.line, "redeem ") {
				chatEqual(t, "redeem has no argument suggestions", h.m.State().Picker == nil, true)
			}
			chatEqual(t, "hint has no side effects", h.m.State().InFlight, 0)
		})
	}
}

func TestPairUXAcceptanceSchemePrefixCompletesAndDraftSurvives(t *testing.T) {
	h := pairingChatHarness(t, true)
	key := "sha256:" + strings.Repeat("a", 64)
	pairingChatList(h, []string{key}, 1)
	v2Type(h, "unsent draft")
	commandCompleteLine(h, "pair reject sha256:aaa")
	commandCompleteItems(t, h, []string{strings.Repeat("a", 12)})
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "scheme removed from displayed choice", h.m.State().CommandLine.Text, "pair reject "+strings.Repeat("a", 12)+" ")
	chatEqual(t, "draft preserved", h.m.State().Draft, "unsent draft")
	h.input(chatKey(tea.KeyEnter, 0))
	req := pairingChatRequest(h, "reject")
	chatEqual(t, "wire retains scheme", req.PairingTarget, key)
}

func TestPairUXAcceptanceAmbiguousShortKeyNeverDecides(t *testing.T) {
	h := pairingChatHarness(t, true)
	prefix := strings.Repeat("a", 12)
	pairingChatList(h, []string{"sha256:" + prefix + strings.Repeat("b", 52), "sha256:" + prefix + strings.Repeat("c", 52)}, 2)
	commandCompleteLine(h, "pair accept "+prefix)
	h.input(chatKey(tea.KeyEscape, 0)) // submit the typed key without choosing a completion
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "collision never chooses first request", h.m.State().InFlight, 0)
	chatEqual(t, "collision does not queue", h.m.State().Queued, 0)
}

func TestPairUXAcceptanceContactLabelsKeepStableIdentities(t *testing.T) {
	key := "sha256:" + strings.Repeat("d", 64)
	// #557: a machine shows as its own name, or "Unnamed" and four hex of
	// its key; never an address or this side's label. A name no other
	// machine here has needs no key (the home desktop, 2026-12-08).
	for i, tc := range []struct{ name, destination, label string }{
		{" Home Mac ", "100.64.0.2:7445", "Home Mac"},
		{"workspace", "100.64.0.2:7445", "Unnamed · dddd"},
		{"", "[fd00::1]:7445", "Unnamed · dddd"},
		{"   ", "", "Unnamed · dddd"},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			row := contactChatRow(key, tc.name, true)
			row.Destination = tc.destination
			h := contactChatHarness(t, row)
			views := contactChatViews(h)
			chatEqual(t, "one contact", len(views), 1)
			chatEqual(t, "label shown", views[0].Label, "⇄ "+tc.label)
			chatEqual(t, "identity unchanged", views[0].Contact, key)
			h.input(chatKey(tea.KeyTab, 0))
			req := h.take(protocol.TypeOperatorContact)
			page := contactMessagesPage(key)
			page.ContactPage.Sync.Dials = tc.destination != ""
			h.reply(req, page)
			h.await(func() bool { return h.m.State().InFlight == 0 })
			top := strings.Split(ansi.Strip(h.m.View().Content), "\n")[0]
			v3Contains(t, top, tc.label) // the top line (§4)
			v3Contains(t, h.m.State().Hint, "to "+tc.label+"'s operator")
			if tc.destination != "" {
				v3Contains(t, top, "this side dials")
			} else {
				v3Contains(t, top, "messages leave at the next sync")
			}
			v2Type(h, "hello")
			h.input(chatKey(tea.KeyEnter, 0))
			sent := h.take(protocol.TypeOperatorContact)
			chatEqual(t, "send addresses full identity", sent.ContactKey, key)
		})
	}
}

func TestPairUXAcceptanceSameDisplayNameNeverMergesContacts(t *testing.T) {
	first := "sha256:" + strings.Repeat("e", 64)
	second := "sha256:" + strings.Repeat("f", 64)
	h := contactChatHarness(t, contactChatRow(first, "same name", false), contactChatRow(second, "same name", false))
	views := contactChatViews(h)
	chatEqual(t, "same names retain two contacts", len(views), 2)
	// The same name with a different key shows apart (#557).
	v3Contains(t, views[0].Label, "same name")
	v3Contains(t, views[1].Label, "same name")
	if views[0].Label == views[1].Label {
		t.Fatalf("two machines with one name show alike: %q", views[0].Label)
	}
	if views[0].ID == views[1].ID || views[0].Contact == views[1].Contact {
		t.Fatal("display name replaced identity")
	}
}

func TestPairUXAcceptancePeerNameCannotInjectTerminalControls(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	h := contactChatHarness(t, contactChatRow(key, "operator\x1b[2J\nforged", false))
	h.input(chatKey(tea.KeyTab, 0))
	if strings.Contains(h.m.View().Content, "\x1b[2J") {
		t.Fatal("contact label injected terminal control")
	}
	chatEqual(t, "untrusted label preserves identity", contactChatViews(h)[0].Contact, key)
}

func TestPairUXAcceptancePickerCandidatesResolveAcrossCollisionsAndPartialLists(t *testing.T) {
	prefix := strings.Repeat("a", 12)
	first := prefix + strings.Repeat("b", 52)
	second := prefix + strings.Repeat("c", 52)
	for _, tc := range []struct {
		name       string
		partial    bool
		otherState string
		want       []string
		selected   int
	}{
		{"pending collision", false, "pending_acceptance", []string{prefix + "b", prefix + "c"}, 0},
		{"pending collision second", false, "pending_acceptance", []string{prefix + "b", prefix + "c"}, 1},
		{"accepted collision", false, "accepted", []string{prefix + "b"}, 0},
		{"rejected collision", false, "rejected", []string{prefix + "b"}, 0},
		{"partial listing", true, "pending_acceptance", []string{first, second}, 0},
		{"partial listing second", true, "pending_acceptance", []string{first, second}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := pairingChatHarness(t, true)
			pairUXRequests(h, []protocol.PairingRequestView{
				{IdentityKey: "sha256:" + first, Name: "first", State: "pending_acceptance"},
				{IdentityKey: "sha256:" + second, Name: "second", State: tc.otherState},
			}, tc.partial)
			commandCompleteLine(h, "pair accept ")
			commandCompleteItems(t, h, tc.want)
			h.input(tea.WindowSizeMsg{Width: 45, Height: 16})
			v2FrameFits(t, h, 45, 16)
			h.input(tea.WindowSizeMsg{Width: 120, Height: 30})
			for i := 0; i < tc.selected; i++ {
				h.input(chatKey(tea.KeyDown, 0))
			}
			h.input(chatKey(tea.KeyEnter, 0))
			req := pairingChatRequest(h, "accept")
			chatEqual(t, "offered prefix resolves to intended full key", req.PairingTarget, "sha256:"+[]string{first, second}[tc.selected])
		})
	}
}

// #557: without a rename here, the name the machine signed wins over the
// one it paired under.
func TestPairUXAcceptanceSignedNameIsTheShownName(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	row := contactChatRow(key, "workspace-at-pairing", true)
	row.MachineName = "siamion-home-sandbox"
	h := contactChatHarness(t, row)
	chatEqual(t, "tab shows the signed name", contactChatViews(h)[0].Label, "⇄ siamion-home-sandbox")
}

// #557, the operator 2026-12-07: a rename here wins on this side only,
// in every shown place, while the pairing panel keeps the machine's own
// name and how to go back to it; its old pairing name appears nowhere.
func TestPairUXAcceptanceLocalRenameWinsHereAndKeepsTheOriginal(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	row := contactChatRow(key, "old-name", true)
	row.MachineName = "new-name"
	row.LocalName = "my-name"
	h := contactChatHarness(t, row)
	chatEqual(t, "tab", contactChatViews(h)[0].Label, "⇄ my-name")
	h.input(chatKey(tea.KeyTab, 0))
	req := h.take(protocol.TypeOperatorContact)
	h.reply(req, contactMessagesPage(key))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	hint := h.m.State().Hint
	v3Contains(t, hint, "to my-name's operator") // §7
	if strings.Contains(hint, "old-name") {
		t.Fatalf("hint shows the old pairing name: %s", hint)
	}
	ph, panel := pairSummaryView(t, row)
	v3Contains(t, panel, "my-name") // one name everywhere (#673); its own name behind ⏎
	if strings.Contains(panel, "new-name") {
		t.Fatalf("the table shows a second name: %s", panel)
	}
	ph.input(chatKey(tea.KeyEnter, 0))
	panel = ansi.Strip(ph.m.View().Content)
	v3Contains(t, panel, "its own name: new-name")
	v3Contains(t, panel, "/pair name --clear goes back")
	if strings.Contains(panel, "old-name") {
		t.Fatalf("the pairing panel shows the old pairing name: %s", panel)
	}
}
