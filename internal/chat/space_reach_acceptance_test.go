package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func reachKey(c string) string { return "sha256:" + strings.Repeat(c, 64) }

// spaceReachScreen shows a space whose roster lists machines, after this
// machine's pairing listing was read as snapshot and then, when given,
// after does more; it is the screen once the roster shows.
func spaceReachScreen(t *testing.T, snapshot protocol.Message, machines []protocol.SpaceWorkspace, after func(*chatHarness)) string {
	t.Helper()
	h := spaceTabsHarness(t)
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), snapshot)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	if after != nil {
		after(h)
	}
	updateSpaceTab(h, "active", 1)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: machines}}}})
	last := machines[len(machines)-1].Workspace[7:11]
	h.await(func() bool { return strings.Contains(ansi.Strip(h.m.View().Content), " · "+last+" · ") })
	return ansi.Strip(h.m.View().Content)
}

// #557: a space lists each person's machines once, each with how this
// machine reaches it: itself, messageable (and whether paired directly
// too), waiting on one side, unpaired here, or not paired yet.
func TestSpaceMachinesSayHowThisMachineReachesThem(t *testing.T) {
	self, viaSpace, direct, waiting, asking, unpaired, stranger := reachKey("1"), reachKey("2"), reachKey("3"), reachKey("4"), reachKey("5"), reachKey("6"), reachKey("7")
	spaceRow := contactChatRow(viaSpace, "bob-sandbox", true)
	spaceRow.SpaceManaged = true
	gone := contactChatRow(unpaired, "eve-old", true)
	at := time.Now().Add(-time.Hour)
	gone.UnpairedAt = &at
	snapshot := contactChatReply(spaceRow, contactChatRow(direct, "carol-mac", true), contactChatRow(waiting, "dave-laptop", false), gone)
	snapshot.PairingResult.SelfIdentity = self
	snapshot.PairingResult.Requests = []protocol.PairingRequestView{{IdentityKey: asking, Name: "erin-desktop", State: "pending_acceptance"}}
	snapshot.PairingResult.RequestsTotal = 1
	screen := spaceReachScreen(t, snapshot, []protocol.SpaceWorkspace{
		{Workspace: self, Name: "siamion-mac", Online: true},
		{Workspace: viaSpace, Name: "bob-sandbox", Online: true},
		{Workspace: direct, Name: "carol-mac"},
		{Workspace: waiting, Name: "dave-laptop"},
		{Workspace: asking, Name: "erin-desktop"},
		{Workspace: unpaired, Name: "eve-old"},
		{Workspace: stranger, Name: "frank-box"},
	}, nil)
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

// A partial listing doesn't say a machine it leaves out isn't paired.
func TestSpaceMachineMissingFromAPartialListingIsUnknown(t *testing.T) {
	snapshot := contactChatReply(contactChatRow(reachKey("2"), "bob-sandbox", true))
	snapshot.PairingResult.ContactsTruncated = true
	screen := spaceReachScreen(t, snapshot, []protocol.SpaceWorkspace{{Workspace: reachKey("7"), Name: "frank-box"}}, nil)
	v3Contains(t, screen, "frank-box · 7777 · offline · no agents shared · pairing not known (partial list)")
}

// A listing that couldn't be read again says so, rather than repeat what
// the last one said.
func TestSpaceMachineReachAfterAFailedReadIsUnreadable(t *testing.T) {
	snapshot := contactChatReply(contactChatRow(reachKey("2"), "bob-sandbox", true))
	screen := spaceReachScreen(t, snapshot, []protocol.SpaceWorkspace{{Workspace: reachKey("2"), Name: "bob-sandbox"}}, func(h *chatHarness) {
		v2Command(h, "/pair status")
		h.reply(pairingChatRequest(h, "status"), protocol.Message{Type: protocol.TypeError, Code: protocol.ErrInternal, Detail: "store busy"})
		h.await(func() bool { return h.m.State().InFlight == 0 })
		h.input(chatKey(tea.KeyEscape, 0))
	})
	v3Contains(t, screen, "bob-sandbox · 2222 · offline · no agents shared · pairing state unreadable now")
}

// What the other side did to the pairing is said, never "can message".
func TestSpaceMachinePausedOrUnpairedByThemSaysSo(t *testing.T) {
	paused := contactChatRow(reachKey("2"), "bob-sandbox", true)
	paused.PeerState = "paused"
	ended := contactChatRow(reachKey("3"), "carol-mac", true)
	ended.PeerState = "unpaired"
	screen := spaceReachScreen(t, contactChatReply(paused, ended), []protocol.SpaceWorkspace{
		{Workspace: reachKey("2"), Name: "bob-sandbox"},
		{Workspace: reachKey("3"), Name: "carol-mac"},
	}, nil)
	v3Contains(t, screen, "bob-sandbox · 2222 · offline · no agents shared · paused by them")
	v3Contains(t, screen, "carol-mac · 3333 · offline · no agents shared · unpaired by them")
}

// This operator's own rename of a machine shows in the space too, as in
// its tab; the space's signed name shows otherwise.
func TestSpaceMachineShowsYourOwnRename(t *testing.T) {
	renamed := contactChatRow(reachKey("2"), "bob-sandbox", true)
	renamed.LocalName = "bobs-build-box"
	screen := spaceReachScreen(t, contactChatReply(renamed), []protocol.SpaceWorkspace{
		{Workspace: reachKey("2"), Name: "bob-sandbox"},
		{Workspace: reachKey("3"), Name: "carol-mac"},
	}, nil)
	v3Contains(t, screen, "bobs-build-box · 2222 · offline")
	v3Contains(t, screen, "carol-mac · 3333 · offline")
	if strings.Contains(screen, "bob-sandbox · 2222") {
		t.Fatal("the space shows the signed name over this operator's own rename")
	}
}

// A roster that lists a machine without a name doesn't hide the name the
// contact already verified: the space shows it as the tab does.
func TestSpaceMachineWithoutARosterNameUsesTheContactsSignedName(t *testing.T) {
	signed := contactChatRow(reachKey("2"), "old-pairing-name", true)
	signed.MachineName = "bob-sandbox"
	paired := contactChatRow(reachKey("3"), "carol-mac", true)
	screen := spaceReachScreen(t, contactChatReply(signed, paired), []protocol.SpaceWorkspace{
		{Workspace: reachKey("2")},
		{Workspace: reachKey("3")},
	}, nil)
	v3Contains(t, screen, "bob-sandbox · 2222 · offline")
	v3Contains(t, screen, "carol-mac · 3333 · offline")
}
