package chat

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Check the whole screen. A current panel and picker can still contradict
// an old result in the footer after Enter on a file that is fetching.
func TestIncomingSaveFeedbackTracksTheRenderedFile(t *testing.T) {
	c := receivingChat(t, 196608)
	c.m.resize(tea.WindowSizeMsg{Width: 128, Height: 26})
	runFileChat(c.m, "list")
	c.line("file save ")
	c.pick("99998888")
	c.held(c.enter())
	fileShows(t, c.m.status, "192.0 KiB")
	c.f.list.Incoming[0].Received = 375854
	c.refreshFiles()
	fileShows(t, c.m.status, "375854 of 375855 bytes")
	c.f.list.Incoming[0].Received = 375855
	c.f.list.Incoming[0].State = protocol.FileVerified
	c.refreshFiles()
	screen := ansi.Strip(c.m.View().Content)
	fileShows(t, screen, "ready to save", "Screen shot.png")
	if strings.Contains(screen, "fetching") || strings.Contains(screen, "192.0 KiB") {
		t.Fatalf("stale transfer after verification: %s", c.m.status)
	}
	c.lineIs("file save ")
	c.offered("99998888")
	c.listOnly()
}

func TestIncomingTypedSaveAndShareDiscardOutdatedAdvice(t *testing.T) {
	for _, arg := range []string{"save 99998888 /tmp/out", "share 99998888 @builder"} {
		c := receivingChat(t, 0)
		runFileChat(c.m, arg)
		fileShows(t, c.m.status, "waiting for the first bytes")
		c.f.list.Incoming[0].State = protocol.FileVerified
		c.refreshFiles()
		if strings.Contains(c.m.status, "waiting for the first bytes") {
			t.Fatalf("%s left %q", arg, c.m.status)
		}
		c.listOnly()
	}
}

func TestIncomingRefreshKeepsUnrelatedCommandFeedback(t *testing.T) {
	c := receivingChat(t, 0)
	runFileChat(c.m, "save 99998888 out")
	c.m.status = "draft kept"
	c.f.list.Incoming[0].State = protocol.FileVerified
	c.refreshFiles()
	c.says("draft kept")
	c.listOnly()
}

func TestIncomingNoticeRespectsUnpairConfirmation(t *testing.T) {
	c := receivingChat(t, 0)
	c.refreshFiles()
	c.m.unpair.card = &unpairCard{}
	if c.m.fileButton() != "" || c.m.toggleFiles() != nil {
		t.Fatal("file shortcut took over an unpair confirmation")
	}
	c.listOnly()
}
