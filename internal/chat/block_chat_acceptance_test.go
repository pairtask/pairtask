package chat_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// /pair block and /pair allow (#507) in the operator chat.

var blockedLab = map[string]any{"identity_key": "sha256:" + strings.Repeat("b", 64), "name": "Lab", "at": "2026-12-01T10:00:00Z", "source": "operator"}

// blockChatHarness is a chat whose broker splits unpair from block (or
// doesn't), paired with Office, with Lab blocked.
func blockChatHarness(t *testing.T, splits bool) (*chatHarness, protocol.PairingContactView) {
	t.Helper()
	caps := slices.DeleteFunc(slices.Clone(protocol.SessionCapabilitiesFor(25)), func(c string) bool { return c == "contact_block" })
	caps = append(caps, "contact_unpair", "pairing_repair")
	if splits {
		caps = append(caps, "contact_block")
	}
	h := pairingChatCapabilities(t, caps)
	h.input(tea.WindowSizeMsg{Width: 180, Height: 60})
	c := unpairChatContact(t, unpairChatOptions{supported: true})
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), blockChatSnapshot(t, c))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	unpairChatOpen(t, h, c)
	return h, c
}

func blockChatSnapshot(t *testing.T, c protocol.PairingContactView) protocol.Message {
	t.Helper()
	wire, err := json.Marshal(map[string]any{"type": "operator_pairing_result", "pairing_result": map[string]any{
		"contacts": []any{c}, "contacts_total": 1, "unpair_available": true, "repair_available": true, "redeem_available": true,
		"block_available": true, "blocked": []any{blockedLab}}})
	if err != nil {
		t.Fatal(err)
	}
	var m protocol.Message
	if err = json.Unmarshal(wire, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestBlockChatCardSaysTeamSpacesAndSendsOneBlock(t *testing.T) {
	h, c := blockChatHarness(t, true)
	v2Command(h, "/pair block")
	view := strings.ToLower(ansi.Strip(h.m.View().Content))
	for _, want := range []string{"block office", "refused in every one, until /pair allow", "/pair block confirm aaaaaaaa"} {
		v3Contains(t, view, want)
	}
	v2Command(h, "/pair block confirm aaaaaaaa")
	req := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "block operation", req.ContactOp, "block")
	chatEqual(t, "full key", req.ContactKey, c.IdentityKey)
	chatEqual(t, "full confirmation", unpairChatFields(t, req)["contact_confirm"], any(c.IdentityKey))
	chatEqual(t, "displayed epoch", req.ContactEpoch, int64(7))
	v3Contains(t, h.m.State().Status, "blocking")
}

func TestBlockChatConfirmationNeverConfirmsAnUnpairCard(t *testing.T) {
	h, _ := blockChatHarness(t, true)
	v2Command(h, "/pair unpair")
	h.m.View()
	v2Command(h, "/pair block confirm aaaaaaaa")
	unpairChatNoRequest(t, h)
	v3Contains(t, h.m.State().Status, "no block card is open")
}

func TestAllowChatNamesABlockedWorkspaceAndSendsItsFullKey(t *testing.T) {
	h, _ := blockChatHarness(t, true)
	v2Command(h, "/pair allow Lab")
	req := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "allow operation", req.ContactOp, "allow")
	chatEqual(t, "full key", req.ContactKey, blockedLab["identity_key"].(string))
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: "allow", ContactKey: req.ContactKey, ContactAllowed: &protocol.ContactAllowView{Lifted: true}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v3Contains(t, h.m.State().Status, "allowed")
}

func TestAllowChatRefusesAShortPrefixOrAnUnknownName(t *testing.T) {
	for _, typed := range []string{"bbbb", "Office", ""} {
		h, _ := blockChatHarness(t, true)
		v2Command(h, strings.TrimSpace("/pair allow "+typed))
		unpairChatNoRequest(t, h)
	}
}

func TestBlockAndAllowChatRefuseOnABrokerThatDoesntSplitThem(t *testing.T) {
	h, _ := blockChatHarness(t, false)
	for _, command := range []string{"/pair block", "/pair allow Lab"} {
		v2Command(h, command)
		unpairChatNoRequest(t, h)
		v3Contains(t, h.m.State().Status, "upgrade it")
	}
}

// blockChatEnded is a chat whose Office was unpaired directly already,
// its pairing epoch kept, and isn't blocked.
func blockChatEnded(t *testing.T) (*chatHarness, protocol.PairingContactView) {
	t.Helper()
	caps := append(slices.Clone(protocol.SessionCapabilitiesFor(25)), "contact_unpair", "pairing_repair", "contact_block")
	h := pairingChatCapabilities(t, caps)
	h.input(tea.WindowSizeMsg{Width: 180, Height: 60})
	c := unpairChatContact(t, unpairChatOptions{supported: true, ended: true})
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), blockChatSnapshot(t, c))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	return h, c
}

func TestBlockChatBlocksAWorkspaceUnpairedAlready(t *testing.T) {
	h, c := blockChatEnded(t)
	v2Command(h, "/pair unpair Office")
	unpairChatNoRequest(t, h)
	v3Contains(t, h.m.State().Status, "/pair block also refuses it in team spaces")
	v2Command(h, "/pair block Office")
	view := strings.ToLower(ansi.Strip(h.m.View().Content))
	v3Contains(t, view, "already unpaired: its history stays read-only")
	v2Command(h, "/pair block confirm aaaaaaaa")
	req := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "block operation", req.ContactOp, "block")
	chatEqual(t, "full key", req.ContactKey, c.IdentityKey)
	chatEqual(t, "kept epoch", req.ContactEpoch, int64(7))
}

func TestBlockChatStaleCardSaysBlockDiscarded(t *testing.T) {
	h, c := blockChatHarness(t, true)
	v2Command(h, "/pair block")
	h.m.View()
	changed := c
	changed.PairingEpoch = 8
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), blockChatSnapshot(t, changed))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v3Contains(t, h.m.State().Status, "block discarded")
	unpairChatNoRequest(t, h)
}
