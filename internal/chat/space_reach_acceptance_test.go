package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #557: a space lists each person's machines once, each with how this
// machine reaches it: itself, messageable (and whether paired directly
// too), waiting on one side, unpaired here, or not paired yet.
func TestSpaceMachinesSayHowThisMachineReachesThem(t *testing.T) {
	key := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	self, viaSpace, direct, waiting, asking, unpaired, stranger := key("1"), key("2"), key("3"), key("4"), key("5"), key("6"), key("7")
	h := spaceTabsHarness(t)

	spaceRow := contactChatRow(viaSpace, "bob-sandbox", true)
	spaceRow.SpaceManaged = true
	gone := contactChatRow(unpaired, "eve-old", true)
	at := time.Now().Add(-time.Hour)
	gone.UnpairedAt = &at
	snapshot := contactChatReply(spaceRow, contactChatRow(direct, "carol-mac", true), contactChatRow(waiting, "dave-laptop", false), gone)
	snapshot.PairingResult.SelfIdentity = self
	snapshot.PairingResult.Requests = []protocol.PairingRequestView{{IdentityKey: asking, Name: "erin-desktop", State: "pending_acceptance"}}
	snapshot.PairingResult.RequestsTotal = 1
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), snapshot)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))

	updateSpaceTab(h, "active", 1)
	roster := h.take(protocol.TypeOperatorSpace)
	machines := []protocol.SpaceWorkspace{
		{Workspace: self, Name: "siamion-mac", Online: true},
		{Workspace: viaSpace, Name: "bob-sandbox", Online: true},
		{Workspace: direct, Name: "carol-mac"},
		{Workspace: waiting, Name: "dave-laptop"},
		{Workspace: asking, Name: "erin-desktop"},
		{Workspace: unpaired, Name: "eve-old"},
		{Workspace: stranger, Name: "frank-box"},
	}
	h.reply(roster, protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: machines}}}})
	h.await(func() bool { return strings.Contains(ansi.Strip(h.m.View().Content), "frank-box") })
	screen := ansi.Strip(h.m.View().Content)
	for _, want := range []string{
		"siamion-mac · 1111 · online · no agents shared · this machine",
		"bob-sandbox · 2222 · online · no agents shared · can message",
		"carol-mac · 3333 · offline · no agents shared · can message · paired directly too",
		"dave-laptop · 4444 · offline · no agents shared · waiting for them to accept",
		"erin-desktop · 5555 · offline · no agents shared · your approval needed",
		"eve-old · 6666 · offline · no agents shared · unpaired by you",
		"frank-box · 7777 · offline · no agents shared · not paired yet",
	} {
		v3Contains(t, screen, want)
	}
	if strings.Contains(screen, "bob-sandbox · 2222 · online · no agents shared · can message · paired directly too") {
		t.Fatal("a machine paired by the space alone reads as paired directly too")
	}
}
