package chat

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Drive the same read that follows the chat's baseline and timer. Only
// broker IO is simulated, and the next timer is left to the test.
func (c *fileTyping) refreshFiles() {
	c.t.Helper()
	cmd := c.m.pollFiles()
	if cmd == nil {
		c.t.Fatal("no file read while connected")
	}
	_, next := c.m.Update(cmd())
	if next == nil {
		c.t.Fatal("file checks stopped")
	}
}

func TestIncomingNoticeFollowsTransferOutsidePanel(t *testing.T) {
	c := receivingChat(t, 0)
	c.m.width = 140
	c.f.list.Incoming[0].State = protocol.FileAwaiting
	c.m.status = "draft kept"
	c.refreshFiles()
	fileShows(t, c.m.footer(), "/file list", "Allow", "home", "Screen shot.png")
	fileShows(t, c.m.noticeRow(), "draft kept") // under the messages now (§5)
	if c.m.panel != nil || c.m.compose.cmd != nil {
		t.Fatal("notice took focus")
	}
	c.f.list.Incoming[0].State = "fetching"
	c.refreshFiles()
	fileShows(t, c.m.footer(), "/file list", "fetching")
	c.f.list.Incoming[0].State = protocol.FileVerified
	c.refreshFiles()
	fileShows(t, c.m.footer(), "ready to save", "/file list")
	c.f.list.Incoming[0].Saved = true
	c.refreshFiles()
	if strings.Contains(c.m.footer(), "/file list") {
		t.Fatal("old notice still there")
	}
	c.says("draft kept")
	c.listOnly()
}

func TestIncomingWatchKeepsPanelAndLineStable(t *testing.T) {
	c := receivingChat(t, 0)
	runFileChat(c.m, "list")
	panel := c.m.panel
	c.line("file save ")
	c.pick("99998888")
	c.f.list.Incoming = append([]protocol.IncomingFileView{
		{OfferID: fileIDVerified, State: protocol.FileVerified, Label: "different.txt", Contact: homeKey},
	}, c.f.list.Incoming...)
	c.f.list.Incoming[1].Received = 196608
	c.refreshFiles()
	if c.m.panel != panel {
		t.Fatal("refresh replaced panel")
	}
	fileShows(t, strings.Join(c.m.fileRows(), "\n"), "192.0 KiB", "367.0 KiB")
	c.held(c.enter())
	c.lineIs("file save ")
	fileShows(t, c.m.status, "192.0 KiB")
	c.f.list.Incoming[1].State = protocol.FileVerified
	c.refreshFiles()
	c.held(c.enter())
	c.lineIs("file save 99998888 ")
	c.listOnly()
}

func TestIncomingWatchRespectsEscapeAndErrors(t *testing.T) {
	c := receivingChat(t, 0)
	runFileChat(c.m, "list")
	c.line("file save ")
	c.key(tea.KeyPressMsg{Code: tea.KeyEsc})
	c.f.err = errors.New("connection failed")
	c.refreshFiles()
	fileShows(t, strings.Join(c.m.fileRows(), "\n"), "Screen shot.png", "could not refresh")
	c.f.err = nil
	c.refreshFiles()
	if strings.Contains(strings.Join(c.m.fileRows(), "\n"), "could not refresh") {
		t.Fatal("stale error")
	}
	c.offered()
	c.lineIs("file save ")
	c.listOnly()
}

func TestIncomingWatchRejectsOutOfOrderReads(t *testing.T) {
	c := receivingChat(t, 0)
	first := c.m.pollFiles()
	if first == nil || c.m.pollFiles() != nil {
		t.Fatal("expected a single background read")
	}
	old := first()
	c.f = &fileRecorder{}
	c.m.opts.Files = c.f
	c.f.list.Incoming = []protocol.IncomingFileView{{OfferID: fileIDStanding, State: protocol.FileVerified, Label: "newer.txt", Contact: homeKey}}
	runFileChat(c.m, "list")
	c.m.Update(old)
	fileShows(t, strings.Join(c.m.fileRows(), "\n"), "newer.txt", "ready to save")
	c.listOnly()
}

func TestIncomingWatchStopsWhenDisconnected(t *testing.T) {
	c := receivingChat(t, 0)
	read := c.m.pollFiles()
	c.m.gen++
	c.m.baseline = false
	c.m.Update(read())
	if c.m.files != nil || c.m.pollFiles() != nil {
		t.Fatal("read outlived session")
	}
	c.m.baseline = true
	c.m.opts.Files = nil
	if c.m.pollFiles() != nil {
		t.Fatal("read without file support")
	}
	c.listOnly()
}
