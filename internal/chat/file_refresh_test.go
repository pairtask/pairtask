package chat

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// If an offer disappears and its prefix is reused, the next Enter must
// never authorize the replacement. Return separate broker snapshots.
func TestIncomingReusedPrefixRequiresChoosingAgain(t *testing.T) {
	c := receivingChat(t, 0)
	c.f.list.Incoming[0].State = protocol.FileAwaiting
	c.line("file allow ")
	c.pick("99998888")
	other := receivingChat(t, 0)
	other.f.list.Incoming[0].State = protocol.FileAwaiting
	other.f.list.Incoming[0].OfferID = "99998888bbbb0000aaaa7777cccc1111"
	c.f = other.f
	c.m.opts.Files = c.f
	c.refreshFiles()
	c.offered()
	c.held(c.enter())
	c.lineIs("file allow ")
	c.offered("99998888")
	c.listOnly()
}

func TestIncomingNearlyCompleteShowsRemainingBytes(t *testing.T) {
	c := receivingChat(t, 375854)
	runFileChat(c.m, "list")
	fileShows(t, strings.Join(c.m.fileRows(), "\n"), "375854 of 375855 bytes")
}

func TestIncomingAllowDoesNotLeaveAStaleStatus(t *testing.T) {
	c := receivingChat(t, 0)
	allow := c.m.runCommand("file", "allow 99998888")
	read := c.m.fileDone(allow().(fileDoneMsg))
	c.settle(read)
	c.f.list.Incoming[0].State = protocol.FileVerified
	c.refreshFiles()
	c.m.width = 140
	fileShows(t, c.m.footer(), "ready to save")
	if strings.Contains(c.m.status, "waiting for the first bytes") {
		t.Fatalf("outdated status: %s", c.m.status)
	}
}

func TestIncomingOnlyTheCurrentTimerCanRead(t *testing.T) {
	c := receivingChat(t, 0)
	c.refreshFiles()
	old := c.m.fileWatch.timer
	runFileChat(c.m, "list")
	next := c.m.fileWatch.timer
	if next == nil || next == old {
		t.Fatal("panel didn't replace idle timer")
	}
	c.m.Update(old)
	if c.m.fileWatch.poll != nil {
		t.Fatal("expired timer caused a read")
	}
	c.m.Update(next)
	if c.m.fileWatch.poll == nil {
		t.Fatal("active panel did not refresh")
	}
	c.m.panelKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	c.listOnly()
}

func TestIncomingKeepTheChosenFileWhileTypingDestination(t *testing.T) {
	c := receivingChat(t, 375855)
	c.f.list.Incoming[0].State = protocol.FileVerified
	c.line("file save ")
	c.pick("99998888")
	c.tab()
	c.lineIs("file save 99998888 ")
	c.more("my folder/out")
	other := receivingChat(t, 375855)
	other.f.list.Incoming[0].State = protocol.FileVerified
	other.f.list.Incoming[0].OfferID = "99998888bbbb0000aaaa7777cccc1111"
	c.f, c.m.opts.Files = other.f, other.f
	c.refreshFiles()
	c.settle(c.enter())
	c.listOnly()
	fileShows(t, c.m.status, "changed")
}

func TestIncomingRecheckBeforeDecision(t *testing.T) {
	c := receivingChat(t, 0)
	c.f.list.Incoming[0].State = protocol.FileAwaiting
	c.line("file allow ")
	c.pick("99998888")
	other := receivingChat(t, 0)
	other.f.list.Incoming[0].State = protocol.FileAwaiting
	other.f.list.Incoming[0].Contact = "another-machine"
	c.f, c.m.opts.Files = other.f, other.f
	c.settle(c.enter())
	c.listOnly()
	fileShows(t, c.m.status, "changed")
}

func TestIncomingNarrowNoticeKeepsShortcut(t *testing.T) {
	c := receivingChat(t, 0)
	c.m.resize(tea.WindowSizeMsg{Width: 40, Height: 20})
	c.m.status = strings.Repeat("x", 80)
	c.refreshFiles()
	fileShows(t, c.m.footer(), "F2 Files")
}
