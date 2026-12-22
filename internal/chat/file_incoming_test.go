package chat

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A received screenshot can be listed before there is a local copy. Exercise
// the same keys as an operator, including Enter on an unavailable choice.
func receivingChat(t *testing.T, offset int64) *fileTyping {
	t.Helper()
	c := newFileTyping(t)
	c.f.list = protocol.FilesResult{Incoming: []protocol.IncomingFileView{
		{OfferID: fileIDStanding, Contact: homeKey, Label: "Screen shot.png", State: "fetching", Size: 375855, Received: offset},
	}}
	return c
}

func fileShows(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("missing %q in %q", part, got)
		}
	}
}

func TestIncomingSavePickerExplainsUnfinishedFile(t *testing.T) {
	c := receivingChat(t, 196608)
	c.line("file save ")
	c.offered("99998888")
	fileShows(t, c.m.argumentLabel("99998888"), "Screen shot.png", "192.0 KiB", "367.0 KiB", "from home")
	c.held(c.enter())
	c.lineIs("file save ")
	fileShows(t, c.m.status, "192.0 KiB", "/file list")
	c.tab()
	c.lineIs("file save ")
	c.listOnly()
}

func TestIncomingSaveShowsAllowBeforeDownload(t *testing.T) {
	c := newFileTyping(t)
	c.line("file save ")
	c.pick(fileAwaiting)
	c.held(c.enter())
	fileShows(t, c.m.status, "/file allow "+fileAwaiting)
	c.lineIs("file save ")
}

func TestIncomingFilesCheckAgainBeforeSaveOrShare(t *testing.T) {
	for _, arg := range []string{"save 99998888 /tmp/out", "share 99998888 @builder"} {
		c := receivingChat(t, 0)
		runFileChat(c.m, arg)
		c.listOnly()
		fileShows(t, c.m.status, "waiting for the first bytes", "/file list")
	}
}

func TestIncomingListExplainsWaitingAndSync(t *testing.T) {
	c := receivingChat(t, 0)
	runFileChat(c.m, "list")
	show := func() string { return strings.Join(c.m.fileRows(), "\n") }
	fileShows(t, show(), "waiting for the first bytes", "367.0 KiB", "home")
	at := time.Date(2026, 1, 1, 16, 19, 0, 0, time.Local)
	c.m.contacts.threads = map[string]*contactThread{
		homeKey: {loaded: true, sync: protocol.ContactSyncView{Dials: true, FailingSince: &at, Failures: 3, LastFailure: "closed"}},
	}
	fileShows(t, show(), "sync failing since 16:19", "/pair check")
	c.m.contacts.threads[homeKey].sync = protocol.ContactSyncView{Live: true}
	if strings.Contains(show(), "sync failing") {
		t.Fatalf("healthy link blamed: %s", show())
	}
	c.listOnly()
}

func TestIncomingListSaveKeyDoesNotWrite(t *testing.T) {
	c := newFileTyping(t)
	runFileChat(c.m, "list")
	fileShows(t, strings.Join(c.m.fileRows(), "\n"), fileVerified, fileAwaiting, "ready to save", "s Save", "a Allow", "d Deny")
	c.settle(c.m.key(tea.KeyPressMsg{Code: 's', Text: "s"}))
	c.lineIs("file save ")
	c.pick(fileVerified)
	c.held(c.enter())
	c.lineIs("file save " + fileVerified + " ")
	fileShows(t, c.m.status, "folder")
	c.more("~/my copy.png")
	c.settle(c.enter())
	if len(c.f.saved) != 3 || c.f.saved[0] != fileIDVerified {
		t.Fatalf("save: %v", c.f.saved)
	}
	fileShows(t, c.m.status, "saved ", c.f.saved[1])
}

func TestIncomingLateListDoesNotReopen(t *testing.T) {
	c := receivingChat(t, 0)
	read := c.m.runCommand("file", "list")
	c.m.key(tea.KeyPressMsg{Code: tea.KeyEsc})
	c.settle(read)
	if c.m.panel != nil {
		t.Fatal("Esc was undone by the late file list")
	}
	c.listOnly()
}
