package chat

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// /file's completions (#690), typed key by key on the command line.

const (
	fileIDVerified = "aaaa1111bbbb2222cccc3333dddd4444"
	fileIDAwaiting = "aaaa1111bbbb9999cccc3333dddd4444" // shares its first twelve with the verified one
	fileIDPending  = "ffff0000eeee1111dddd2222cccc3333"
	fileIDStanding = "9999888877776666555544443333222a"

	// What the picker shows for each: the start no other listed file has.
	fileVerified = "aaaa1111bbbb2"
	fileAwaiting = "aaaa1111bbbb9"
	filePending  = "ffff0000"
)

// fileTyping is a chat in home's tab with one file in each state a word
// acts on, a standing offer no word does, and a received one whose ID
// isn't hex.
type fileTyping struct {
	t *testing.T
	m *Model
	f *fileRecorder
}

func newFileTyping(t *testing.T) *fileTyping {
	t.Helper()
	m, f := fileChat()
	f.list.Incoming = []protocol.IncomingFileView{
		{OfferID: fileIDVerified, Contact: homeKey, Label: "report.pdf", Size: 23, State: protocol.FileVerified},
		{OfferID: fileIDAwaiting, Contact: homeKey, Label: "tool.sh", Size: 5, Exec: true, State: protocol.FileAwaiting},
		{OfferID: "not-hex;rm", Contact: homeKey, Label: "odd", State: protocol.FileVerified},
	}
	f.list.Offered = []protocol.OfferedFileView{
		{OfferID: fileIDPending, Contact: homeKey, Label: "notes.txt", From: "author", State: protocol.FilePending},
		{OfferID: fileIDStanding, Contact: homeKey, Label: "old.txt", State: "offered"},
	}
	m.agents.list = []protocol.AgentPresence{{AgentID: "builder"}, {AgentID: "tester"}}
	return &fileTyping{t: t, m: m, f: f}
}

// key presses one key on the command line and runs the reads it asks for,
// as the program would; it returns what the key itself ran.
func (c *fileTyping) key(msg tea.KeyPressMsg) tea.Cmd {
	cmd := c.m.commandLineKey(msg)
	c.settle(c.m.fileChoiceReads())
	return cmd
}

// settle runs a command and gives the model what it answers.
func (c *fileTyping) settle(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, each := range msg {
			c.settle(each)
		}
	default:
		c.m.Update(msg)
	}
}

// line opens a command line and types text on it.
func (c *fileTyping) line(text string) {
	c.m.openCommandLine()
	c.more(text)
}

func (c *fileTyping) more(text string) {
	for _, r := range text {
		c.key(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// unread types text on a fresh line and asks for its list without
// answering: the read comes back for the test to settle.
func (c *fileTyping) unread(text string) tea.Cmd {
	c.m.openCommandLine()
	for _, r := range text {
		c.m.commandLineKey(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return c.m.fileChoiceReads()
}

func (c *fileTyping) enter() tea.Cmd { return c.key(tea.KeyPressMsg{Code: tea.KeyEnter}) }
func (c *fileTyping) tab()           { c.key(tea.KeyPressMsg{Code: tea.KeyTab}) }

func (c *fileTyping) items() []string {
	if p := c.m.compose.openPicker(PickerArgument); p != nil {
		return p.items
	}
	return nil
}

func (c *fileTyping) text() string {
	if c.m.compose.cmd == nil {
		return ""
	}
	return c.m.compose.cmd.input.Value()
}

// pick moves the highlight to item.
func (c *fileTyping) pick(item string) {
	c.t.Helper()
	i := slices.Index(c.items(), item)
	if i < 0 {
		c.t.Fatalf("%q isn't offered: %v (line %q, status %q)", item, c.items(), c.text(), c.m.status)
	}
	c.m.compose.picker.selected = i
}

func (c *fileTyping) offered(want ...string) {
	c.t.Helper()
	if got := c.items(); !slices.Equal(got, want) {
		c.t.Fatalf("offered %v, want %v (line %q, status %q)", got, want, c.text(), c.m.status)
	}
}

func (c *fileTyping) lineIs(want string) {
	c.t.Helper()
	if got := c.text(); got != want {
		c.t.Fatalf("line %q, want %q (status %q)", got, want, c.m.status)
	}
}

func (c *fileTyping) says(want string) {
	c.t.Helper()
	if c.m.status != want {
		c.t.Fatalf("status %q, want %q (line %q)", c.m.status, want, c.text())
	}
}

// listOnly: nothing but lists went to the broker, and no file moved.
func (c *fileTyping) listOnly() {
	c.t.Helper()
	for _, r := range c.f.calls {
		if r.Op != protocol.FilesList {
			c.t.Fatalf("completion ran %+v", r)
		}
	}
	if moved := len(c.f.offers) + len(c.f.saved); moved != 0 {
		c.t.Fatalf("completion sent %v or saved %v", c.f.offers, c.f.saved)
	}
}

// held: the key ran nothing, and nothing was decided or moved.
func (c *fileTyping) held(cmd tea.Cmd) {
	c.t.Helper()
	if cmd != nil {
		c.t.Fatalf("the key ran a command (line %q, status %q)", c.text(), c.m.status)
	}
	c.listOnly()
}

// fileOp is a request to the broker by what matters of it.
type fileOp struct{ op, offer, agent string }

// ran: the last request to the broker was want.
func (c *fileTyping) ran(want fileOp) {
	c.t.Helper()
	last := c.f.calls[len(c.f.calls)-1]
	if got := (fileOp{last.Op, last.OfferID, last.Agent}); got != want {
		c.t.Fatalf("ran %+v, want %+v (status %q)", got, want, c.m.status)
	}
}

// fileGone is an offer by what matters of it.
type fileGone struct{ contact, path, to string }

// sent: one file went out to home, the one at path, to these agents.
func (c *fileTyping) sent(path string, to ...string) {
	c.t.Helper()
	if len(c.f.offers) != 1 {
		c.t.Fatalf("offers %v (status %q)", c.f.offers, c.m.status)
	}
	o := c.f.offers[0]
	got, want := fileGone{o.Contact, o.Path, strings.Join(o.To, ",")}, fileGone{homeKey, path, strings.Join(to, ",")}
	if got != want {
		c.t.Fatalf("sent %+v, want %+v", got, want)
	}
}

func TestFileMenuOffersItsWords(t *testing.T) {
	c := newFileTyping(t)
	c.line("file")
	c.held(c.enter()) // bare: the menu, nothing run
	c.offered("send", "list", "save", "allow", "deny", "share")
	c.lineIs("file ")
	if c.m.panel != nil {
		t.Fatalf("the menu opened a panel: %v", c.m.panel)
	}
	for _, word := range fileWords {
		if row := c.m.argumentLabel(word); !strings.Contains(row, word+" ") || !strings.Contains(row, fileMenu[word]) {
			t.Errorf("row for %s: %q", word, row)
		}
	}
	c.more("sa")
	c.offered("save")
}

func TestFileMenuOffersSendOnlyWhereItRuns(t *testing.T) {
	c := newFileTyping(t)
	for _, key := range []viewKey{{}, roomKey("studio"), c.m.hostedTab(homeKey, "studio")} {
		c.m.conv.selected = key
		c.line("file ")
		c.offered("list", "save", "allow", "deny", "share")
	}
}

func TestFileMenuNeedsATransport(t *testing.T) {
	c := newFileTyping(t)
	c.m.opts.Files = nil
	c.line("file ")
	c.offered()
}

func TestFileWordsOfferTheFilesTheyApplyTo(t *testing.T) {
	for word, want := range map[string][]string{
		"save":  {fileVerified},
		"share": {fileVerified},
		"allow": {fileAwaiting, filePending},
		"deny":  {fileAwaiting, filePending},
		"list":  nil,
	} {
		c := newFileTyping(t)
		c.line("file " + word + " ")
		c.offered(want...)
		c.listOnly()
		if len(c.f.calls) != 1 {
			t.Errorf("%s: %d reads for one command line", word, len(c.f.calls))
		}
		if c.m.panel != nil {
			t.Errorf("%s: the quiet read opened a panel", word)
		}
	}
}

func TestFileChoicesShowWhatTheyAre(t *testing.T) {
	c := newFileTyping(t)
	c.line("file allow ")
	for item, want := range map[string][]string{
		fileAwaiting: {"tool.sh", "5 bytes", "from home", protocol.FileAwaiting, "executable"},
		filePending:  {"notes.txt", "to home", "@author", protocol.FilePending},
	} {
		row := c.m.argumentLabel(item)
		for _, w := range append(want, item) {
			if !strings.Contains(row, w) {
				t.Errorf("row for %s lacks %q: %q", item, w, row)
			}
		}
	}
	c.more("ff")
	c.offered(filePending)
}

func TestFileChoiceRunsWhatItNames(t *testing.T) {
	c := newFileTyping(t)
	c.line("file allow ")
	c.pick(filePending)
	c.settle(c.enter())
	c.ran(fileOp{protocol.FilesApprove, fileIDPending, ""})
}

func TestFileShareOffersTheAgentsHere(t *testing.T) {
	c := newFileTyping(t)
	c.line("file sh")
	c.tab()
	c.lineIs("file share ")
	c.pick(fileVerified)
	c.held(c.enter()) // the file alone isn't a whole line: the agents are offered
	c.offered("@builder", "@tester")
	c.pick("@tester")
	c.settle(c.enter())
	c.ran(fileOp{protocol.FilesRelease, fileIDVerified, "tester"})
}

func TestFileSaveWaitsForItsPath(t *testing.T) {
	c := newFileTyping(t)
	c.line("file save ")
	c.pick(fileVerified)
	c.held(c.enter())
	c.lineIs("file save " + fileVerified + " ")
	if c.m.status == "" {
		t.Fatal("the line doesn't say what it lacks")
	}
	c.more("out dir/")
	c.settle(c.enter())
	if !slices.Equal(c.f.saved, []string{fileIDVerified, "out dir/", "report.pdf"}) {
		t.Fatalf("saved %v (status %q)", c.f.saved, c.m.status)
	}
}

func TestFileWordWithNothingToOfferSaysSo(t *testing.T) {
	for word, note := range fileNone {
		c := newFileTyping(t)
		c.f.list = protocol.FilesResult{}
		c.line("file " + word)
		c.held(c.enter())
		c.says(note)
	}
}

// An Enter that comes before the list has been read waits for it, then
// offers what it would have.
func TestFileEnterWaitsForTheList(t *testing.T) {
	c := newFileTyping(t)
	read := c.unread("file allow")
	c.held(c.m.commandLineKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	c.says(fileReading)
	if again := c.m.fileChoiceReads(); again != nil {
		t.Fatal("the list was asked for twice")
	}
	c.settle(read)
	c.offered(fileAwaiting, filePending)
	c.lineIs("file allow ")
	c.says("")
	c.listOnly()
}

func TestFileEnterSaysWhyTheListFailed(t *testing.T) {
	c := newFileTyping(t)
	c.f.err = &filexfer.BrokerError{Code: "refusal", Detail: "blocked by receiver"}
	read := c.unread("file allow")
	c.m.commandLineKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	c.settle(read)
	c.says("/file: blocked by receiver")
	c.listOnly()
}

// A list that arrives for a command line since closed fills no picker.
func TestFileListForAClosedLineIsKeptQuietly(t *testing.T) {
	c := newFileTyping(t)
	read := c.unread("file ")
	c.m.closeCommandLine()
	c.settle(read)
	if c.m.files == nil {
		t.Fatal("the list read was dropped")
	}
	if c.m.compose.picker != nil {
		t.Fatalf("a picker opened on a closed line: %v", c.m.compose.picker)
	}
	if c.m.panel != nil {
		t.Fatalf("a panel opened: %v", c.m.panel)
	}
}

// The key path itself asks for the list: no test helper stands in for it.
func TestFileKeysAskForTheList(t *testing.T) {
	c := newFileTyping(t)
	c.m.openCommandLine()
	for _, r := range "file " {
		c.m.key(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if !c.m.compose.cmd.files.asked {
		t.Fatal("typing /file asked for nothing")
	}
}

func TestFilePastedNameReadsNothing(t *testing.T) {
	c := newFileTyping(t)
	c.m.openCommandLine()
	c.m.paste(tea.PasteMsg{Content: "file allow "})
	c.lineIs("file allow ")
	if c.m.fileChoiceReads() != nil {
		t.Fatal("a pasted command name read files")
	}
}

// sendFolder is a folder to send from: files, a folder, a link to a
// folder, a dotfile, a name the terminal can't show plainly, and names
// the send command would read as something else: one ending in an @word,
// one ending in a space, one starting with one, and a folder ending in an
// @word.
func sendFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{
		"alpha.txt", "Beta notes.txt", "Beta plan.txt", ".hidden", "bad\x1bname", "My Docs/inner.txt",
		"alpha.txt @worker", "alpha.txt ", " lead.txt", "team @home/inside.txt",
	} {
		sendFile(t, dir+"/"+name)
	}
	if err := os.Mkdir(filepath.Join(dir, "My Docs", "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "My Docs"), filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func sendFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFileSendOffersAFoldersEntries(t *testing.T) {
	dir := sendFolder(t)
	c := newFileTyping(t)
	c.line("file send " + dir + "/")
	// A name starting with a space is kept inside a path; alone it would
	// lose the space, so the chat's own folder never offers it.
	c.offered(dir+"/../", dir+"/ lead.txt", dir+"/alpha.txt", dir+"/Beta notes.txt", dir+"/Beta plan.txt", dir+"/linked/", dir+"/My Docs/")
	if row := c.m.argumentLabel(dir + "/My Docs/"); row != "  My Docs/" {
		t.Fatalf("row %q", row)
	}
	c.more(".")
	c.offered(dir + "/.hidden")
	c.listOnly()
}

func TestFileSendCompletesThroughFoldersAndSpaces(t *testing.T) {
	dir := sendFolder(t)
	c := newFileTyping(t)
	c.line("file send " + dir + "/my")
	c.offered(dir + "/My Docs/") // whatever its case, when nothing matches exactly
	c.tab()
	c.lineIs("file send " + dir + "/My Docs/")            // a folder's path goes on: no space
	c.offered("Docs/../", "Docs/deep/", "Docs/inner.txt") // each replaces the word after the last space
	if row := c.m.argumentLabel("Docs/inner.txt"); row != "  inner.txt" {
		t.Fatalf("row %q", row)
	}
	c.more("in")
	c.tab()
	c.lineIs("file send " + dir + "/My Docs/inner.txt ")

	c.line("file send " + dir + "/Beta n")
	c.offered("notes.txt")
	c.tab()
	c.lineIs("file send " + dir + "/Beta notes.txt ")
	c.listOnly()
}

func TestFileSendCompletesHomeAndTheChatsFolder(t *testing.T) {
	dir := sendFolder(t)
	t.Setenv("HOME", dir)
	t.Chdir(filepath.Join(dir, "My Docs"))
	c := newFileTyping(t)
	c.line("file send ~/al")
	c.offered("~/alpha.txt")
	c.line("file send ")
	c.offered("/", "~/", "../", "deep/", "inner.txt")
	c.line("file send no such folder/")
	c.offered()
}

// From a home with almost nothing in it, as a sandbox's is, any folder is
// reached by picks alone: up out of it, or from the top of the disk.
func TestFileSendPicksItsWayOutOfTheChatsFolder(t *testing.T) {
	root := sendFolder(t)
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(filepath.Join(home, "go"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Chdir(home)
	c := newFileTyping(t)
	c.line("file send ")
	c.offered("/", "~/", "../", "go/")
	c.pick("../")
	c.held(c.enter())
	c.lineIs("file send ../")
	c.offered("../../", "../ lead.txt", "../alpha.txt", "../Beta notes.txt", "../Beta plan.txt", "../home/", "../linked/", "../My Docs/")
	c.pick("../My Docs/")
	c.held(c.enter())
	c.offered("Docs/../", "Docs/deep/", "Docs/inner.txt")
	c.pick("Docs/inner.txt")
	c.held(c.enter())
	c.settle(c.enter())
	c.sent("../My Docs/inner.txt")

	top := newFileTyping(t)
	top.line("file send ")
	top.pick("/")
	top.held(top.enter())
	top.lineIs("file send /")
	if items := top.items(); slices.Contains(items, "/../") || len(items) == 0 {
		t.Fatalf("the top of the disk offers %v", items)
	}
	top.line("file send ~/al")
	top.offered() // a typed name lists matching entries only, here none
}

// A pick never sends: Enter on a folder goes into it, Enter on a file
// fills the line, and only the next Enter sends.
func TestFileSendPickNeverSends(t *testing.T) {
	dir := sendFolder(t)
	c := newFileTyping(t)
	c.line("file send " + dir + "/")
	c.pick(dir + "/My Docs/")
	c.held(c.enter())
	c.offered("Docs/../", "Docs/deep/", "Docs/inner.txt")
	c.pick("Docs/inner.txt")
	c.held(c.enter())
	c.says(fileSendNote)
	c.more("@")
	c.offered("@worker") // the agents that machine shares
	c.pick("@worker")
	c.held(c.enter())
	c.says(fileSendNote)
	c.settle(c.enter())
	c.sent(dir+"/My Docs/inner.txt", "worker")
}

// A file named in full sends on its own Enter, though longer names share
// its start.
func TestFileSendTypedInFull(t *testing.T) {
	dir := sendFolder(t)
	sendFile(t, filepath.Join(dir, "alpha.txt.bak"))
	c := newFileTyping(t)
	c.line("file send " + dir + "/alpha.txt")
	c.offered(dir+"/alpha.txt", dir+"/alpha.txt.bak")
	c.settle(c.enter())
	c.sent(dir + "/alpha.txt")
}

// Enter on a folder's name completes it and sends nothing: a folder isn't
// a file to send, picked or typed.
func TestFileSendNeverSendsAFolder(t *testing.T) {
	dir := sendFolder(t)
	c := newFileTyping(t)
	c.line("file send " + dir + "/My")
	c.held(c.enter())
	c.lineIs("file send " + dir + "/My Docs/")

	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	c.line("file send " + dir + "/empt")
	c.held(c.enter())
	c.says(fileFolderNote) // nothing in it to pick
	c.held(c.enter())
	c.says(fileFolderNote)
}

// Enter on a bare send offers the chat's own folder, or says where send
// runs.
func TestFileSendAloneOffersTheChatsFolder(t *testing.T) {
	t.Chdir(sendFolder(t))
	c := newFileTyping(t)
	c.line("file send")
	c.held(c.enter())
	c.lineIs("file send ")
	c.offered("/", "~/", "../", "alpha.txt", "Beta notes.txt", "Beta plan.txt", "linked/", "My Docs/")

	c.line("file ")
	c.pick("send")
	c.held(c.enter())
	c.says(filePathNote)
	c.offered("/", "~/", "../", "alpha.txt", "Beta notes.txt", "Beta plan.txt", "linked/", "My Docs/")

	c.m.conv.selected = roomKey("studio")
	c.line("file send")
	c.held(c.enter())
	c.says(fileTabNote)
}

// A name the send command would read as another path, or as a path and an
// agent, is never offered: what is picked is what is sent, to nobody else.
func TestFileSendPickIsSentAsPicked(t *testing.T) {
	dir := sendFolder(t)
	c := newFileTyping(t)
	c.line("file send " + dir + "/al")
	c.offered(dir + "/alpha.txt")
	c.pick(dir + "/alpha.txt")
	c.held(c.enter())
	c.settle(c.enter())
	c.sent(dir + "/alpha.txt")

	c.line("file send " + dir + "/team @home/")
	c.offered() // nothing under a folder the command would cut the path at
	c.line("file send " + dir + "/team")
	c.offered()
}

// Every path offered, at any depth, is read back by the command as the
// same path with no agent tagged.
func TestFileSendChoicesRoundTrip(t *testing.T) {
	dir := sendFolder(t)
	c := newFileTyping(t)
	for _, typed := range []string{dir + "/", dir + "/My Docs/", dir + "/linked/"} {
		c.line("file send " + typed)
		if len(c.items()) == 0 {
			t.Fatalf("nothing offered in %q", typed)
		}
		for _, item := range c.items() {
			line := c.text()[:strings.LastIndex(c.text(), " ")+1] + item
			path, to := splitTagged(afterWord(strings.TrimSpace(strings.TrimPrefix(line, "file "))))
			if want := typed + c.m.compose.cmd.files.paths[item]; path != want || len(to) != 0 {
				t.Errorf("%q is read as %q to %v, want %q", item, path, to, want)
			}
		}
	}
}

func TestFileSendOutsideAMachinesTabOffersNoPath(t *testing.T) {
	dir := sendFolder(t)
	c := newFileTyping(t)
	c.m.conv.selected = roomKey("studio")
	c.line("file send " + dir + "/")
	c.offered()
	if len(c.m.compose.cmd.files.dirs) != 0 {
		t.Fatal("a folder was read where send can't run")
	}
}

func TestOfferIDStartIsUnambiguous(t *testing.T) {
	all := []offerID{"aaaa1111bbbb2222", "aaaa1111bbbb9999", "cccc0000dddd1111", "same", "same"}
	for id, want := range map[offerID]string{
		"aaaa1111bbbb2222": "aaaa1111bbbb2",
		"cccc0000dddd1111": "cccc0000",
		"same":             "same",
	} {
		if got := id.start(all); got != want {
			t.Errorf("%s starts %s, want %s", id, got, want)
		}
	}
}

func TestOfferIDOnTheLineIsHex(t *testing.T) {
	for id, want := range map[offerID]bool{"abc123": true, "": false, "ABC": false, "ab;rm": false, "ab cd": false} {
		if id.hex() != want {
			t.Errorf("hex(%q) = %v", id, !want)
		}
	}
}

// A folder with more entries than the picker shows is cut, not dropped.
func TestFileSendBoundsALongFolder(t *testing.T) {
	entries := make([]dirEntry, pathChoicesMax+50)
	for i := range entries {
		entries[i] = dirEntry{name: "f" + string(rune('a'+i%26)) + string(rune('a'+i/26))}
	}
	if got := (sendPath{fragment: "f"}).matching(entries); len(got) != pathChoicesMax {
		t.Fatalf("%d entries offered", len(got))
	}
}

// "../" after a link to a folder lists what the send would open: the
// folder above the link's target, not the one the link sits in.
func TestFileSendUpFromALinkFollowsTheLink(t *testing.T) {
	root := t.TempDir()
	sendFile(t, filepath.Join(root, "here", "same.txt"))
	sendFile(t, filepath.Join(root, "there", "target", "x.txt"))
	sendFile(t, filepath.Join(root, "there", "same.txt"))
	if err := os.Symlink(filepath.Join(root, "there", "target"), filepath.Join(root, "here", "link")); err != nil {
		t.Fatal(err)
	}
	c := newFileTyping(t)
	c.line("file send " + root + "/here/link/../")
	c.offered(root+"/here/link/../../", root+"/here/link/../same.txt", root+"/here/link/../target/")
	c.pick(root + "/here/link/../same.txt")
	c.held(c.enter())
	c.settle(c.enter())
	c.sent(root + "/here/link/../same.txt")
}

// A path pasted or dragged in a shell's spelling, with its spaces escaped
// or in quotes, sends the file it names.
func TestFileSendTakesAShellSpelledPath(t *testing.T) {
	for _, typed := range []string{`/Beta\ notes.txt`, `'/Beta notes.txt'`} {
		dir := sendFolder(t)
		c := newFileTyping(t)
		line := "file send " + dir + typed
		if typed[0] == '\'' {
			line = "file send '" + dir + typed[1:]
		}
		c.line(line)
		c.settle(c.enter())
		c.sent(dir + "/Beta notes.txt")
	}
}

// When a file's name is the text exactly as typed, backslash and all, that
// file goes: the shell's spelling is read only when no such file exists.
func TestFileSendPrefersTheLiteralName(t *testing.T) {
	dir := t.TempDir()
	sendFile(t, filepath.Join(dir, `odd\ name.txt`))
	sendFile(t, filepath.Join(dir, "odd name.txt"))
	c := newFileTyping(t)
	c.line("file send " + dir + `/odd\ name.txt`)
	c.settle(c.enter())
	c.sent(dir + `/odd\ name.txt`)
}
