package chat

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A file should be discoverable without visiting a machine's tab. Exercise
// both the clickable footer and keyboard, with a sidebar and long label.
func TestIncomingFooterOpensListWithoutLosingDraft(t *testing.T) {
	for _, width := range []int{32, 80, 148} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			c := receivingChat(t, 0)
			c.f.list.Incoming[0].Label = strings.Repeat("file 照片", 18) + "\x1b]52;bad\a"
			c.m.sidebar = true
			c.m.resize(tea.WindowSizeMsg{Width: width, Height: 23})
			c.m.compose.setDraft("draft in progress", true)
			c.m.status = "draft kept"
			c.refreshFiles()
			line := c.m.footer()
			fileShows(t, line, "F2 Files")
			fileShows(t, c.m.noticeRow(), "draft kept") // the chat's own notice sits under the messages (§5)
			if strings.Contains(line, "\x1b]52;") || ansi.StringWidth(line) != c.m.innerWidth() {
				t.Fatalf("unsafe or overflowing notice %q", line)
			}
			x := c.m.termWidth - c.m.width + c.m.filesAt[0] + 1 // on the notice, wherever the footer put it (§7)
			c.settle(c.m.mouseDown(tea.Mouse{X: x, Y: 22, Button: tea.MouseLeft}))
			if !c.m.filesPanelOpen() {
				t.Fatal("the file notice did not open the panel")
			}
			key := tea.KeyPressMsg{Code: tea.KeyF2}
			c.m.key(key)
			if c.m.panel != nil {
				t.Fatal("F2 didn't close the list")
			}
			c.settle(c.m.key(key))
			if !c.m.filesPanelOpen() || c.m.compose.editor.Value() != "draft in progress" {
				t.Fatal("F2 lost a draft or failed to reopen")
			}
			c.listOnly()
		})
	}
}

func TestIncomingFooterLeavesOtherInputAlone(t *testing.T) {
	c := receivingChat(t, 0)
	c.m.resize(tea.WindowSizeMsg{Width: 90, Height: 18})
	c.refreshFiles()
	c.m.mouseDown(tea.Mouse{X: 0, Y: 17, Button: tea.MouseLeft})
	c.line("chat ")
	c.m.mouseDown(tea.Mouse{X: 89, Y: 17, Button: tea.MouseLeft})
	c.m.key(tea.KeyPressMsg{Code: tea.KeyF2})
	if c.m.panel != nil {
		t.Fatal("click outside notice or while editing took over")
	}
	c.lineIs("chat ")
	c.listOnly()
}

func TestIncomingMenuAppearsWithoutTab(t *testing.T) {
	c := receivingChat(t, 0)
	c.m.openCommandLine()
	for _, r := range "file " {
		c.settle(c.m.key(tea.KeyPressMsg{Code: r, Text: string(r)}))
	}
	c.offered("send", "list", "save", "allow", "deny", "share")
	c.more("save ")
	fileShows(t, c.m.commandHint(), "1 file", "fetching")
	c.more("99998888")
	c.held(c.enter())
	fileShows(t, c.m.status, "waiting for the first bytes")
	c.listOnly()
}

func TestIncomingPanelDecisionsAreExplicit(t *testing.T) {
	for key, verb := range map[rune]string{'a': "allow", 'd': "deny", 'h': "share"} {
		c := newFileTyping(t)
		runFileChat(c.m, "list")
		c.settle(c.m.key(tea.KeyPressMsg{Code: key, Text: string(key)}))
		c.lineIs("file " + verb + " ")
		c.listOnly()
	}
}

func TestIncomingWatchDoesNotSwitchDecisionTarget(t *testing.T) {
	c := newFileTyping(t)
	c.line("file allow ")
	c.pick(fileAwaiting)
	c.f.list.Incoming = []protocol.IncomingFileView{}
	c.refreshFiles()
	c.offered()
	c.held(c.enter())
	c.lineIs("file allow ")
	c.offered(filePending)
	c.listOnly()
}
