package chat

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// /file's completions (#690): its words, the files each word applies to,
// the agents to share with or send to, and the path of a file to send.
// The list of files and a folder's entries are read outside Update, for
// the command line being typed, and fill the picker when they arrive.

// fileWords are /file's words in menu order; fileMenu says what each does,
// beside it in the picker.
var fileWords = []string{"send", "list", "save", "allow", "deny", "share"}

var fileMenu = map[string]string{
	"send":  "a file to this machine: its path, then @agent for one of its agents",
	"list":  "the files received and sent",
	"save":  "a received file, to a path or into a folder",
	"allow": "let a waiting file through",
	"deny":  "refuse a waiting file",
	"share": "give a received file to an agent here",
}

// fileNone says why a word that names a file has none to offer.
var fileNone = map[string]string{
	"save":  "no received file to save; /file list shows them",
	"share": "no received file to share; /file list shows them",
	"allow": "no file is waiting for a decision; /file list shows them",
	"deny":  "no file is waiting for a decision; /file list shows them",
}

const (
	fileReading    = "reading files…"
	fileFolderNote = "that is a folder: pick a file in it, or type its name"
	fileSendNote   = "press Enter to send it; @agent first sends it to one of that machine's agents"
	filePathNote   = "type the file's path; Tab completes it"
	fileTabNote    = "/file send: open a paired machine's tab first"
)

// pathChoicesMax bounds a folder's picker; typing narrows a longer one.
const pathChoicesMax = 200

// dirEntriesMax bounds how much of a folder is read.
const dirEntriesMax = 4096

// fileLine is what a /file command line has read for its choices.
type fileLine struct {
	asked, read bool // the list of files: asked for, answered
	prefix      string
	target      fileTarget
	dirs        map[folder]dirRead // the folders asked for
	paths       map[string]string  // each path choice's row: the entry's own name
}

// dirRead is a folder's entries, once read.
type dirRead struct {
	entries []dirEntry
	done    bool
}

type dirEntry struct {
	name string
	dir  bool
}

// fileCompletions offer /file's words, then what the word takes: a path
// and that machine's agents for send, the files it applies to for save,
// allow, deny and share, and the agents here after share's file.
func (m *Model) fileCompletions(l argLine) []string {
	switch {
	case !m.hasFiles():
		return nil
	case len(l.words) == 0:
		return withPrefix(m.fileWordsHere(), l.current)
	case l.words[0] == "send":
		return m.sendCompletions(l)
	case len(l.words) == 1:
		return m.offerChoices(l)
	case len(l.words) == 2 && l.words[0] == "share":
		return m.mentionCompletions(l, m.agentCandidates)
	}
	return nil
}

// fileWordsHere are the words this tab can run: send only in a paired
// machine's own tab, and first there.
func (m *Model) fileWordsHere() []string {
	if m.sendsHere() {
		return fileWords
	}
	return fileWords[1:]
}

// sendsHere: the open tab is a paired machine's own, where /file send runs.
func (m *Model) sendsHere() bool {
	key := m.conv.selected
	return key.isContact() && !key.isHosted()
}

// namesFile: the word takes a listed file's ID.
func namesFile(word string) bool { return fileNone[word] != "" }

// fileChoice is a listed file a /file word can name.
type fileChoice struct {
	id  string // the start of its ID that names it among those listed
	row string // its name, size, machine and state
}

// offerChoices are the IDs of the files the line's word applies to, as
// last read.
func (m *Model) offerChoices(l argLine) []string {
	var out []string
	for _, c := range m.fileChoices(l.words[0]) {
		if strings.HasPrefix(c.id, l.current) {
			out = append(out, c.id)
		}
	}
	return out
}

// Save also explains why an incoming file isn't ready. Share only lists
// verified files. Allow and deny list both kinds of pending decisions.
func (m *Model) fileChoices(word string) []fileChoice {
	res := m.files
	if res == nil {
		return nil
	}
	ids := listedIDs(res)
	switch word {
	case "save":
		ready := m.receivedChoices(res, ids, verifiedFile)
		return append(ready, m.receivedChoices(res, ids, func(f protocol.IncomingFileView) bool { return !verifiedFile(f) })...)
	case "share":
		return m.receivedChoices(res, ids, verifiedFile)
	case "allow", "deny":
		return append(m.receivedChoices(res, ids, awaitingFile), m.pendingChoices(res, ids)...)
	}
	return nil
}

func verifiedFile(f protocol.IncomingFileView) bool { return f.State == protocol.FileVerified }
func awaitingFile(f protocol.IncomingFileView) bool { return f.State == protocol.FileAwaiting }

// receivedChoices are the received files that fit.
func (m *Model) receivedChoices(res *protocol.FilesResult, ids []offerID, fits func(protocol.IncomingFileView) bool) []fileChoice {
	var out []fileChoice
	for _, f := range res.Incoming {
		if id := offerID(f.OfferID); fits(f) && id.hex() {
			out = append(out, fileChoice{id.start(ids), m.incomingWords(f)})
		}
	}
	return out
}

// pendingChoices are the agents' files waiting to go.
func (m *Model) pendingChoices(res *protocol.FilesResult, ids []offerID) []fileChoice {
	var out []fileChoice
	for _, f := range res.Offered {
		if id := offerID(f.OfferID); f.State == protocol.FilePending && id.hex() {
			out = append(out, fileChoice{id.start(ids), m.offeredWords(f)})
		}
	}
	return out
}

// offerID is a listed file's ID.
type offerID string

func listedIDs(res *protocol.FilesResult) []offerID {
	ids := make([]offerID, 0, len(res.Incoming)+len(res.Offered))
	for _, f := range res.Incoming {
		ids = append(ids, offerID(f.OfferID))
	}
	for _, f := range res.Offered {
		ids = append(ids, offerID(f.OfferID))
	}
	return ids
}

// start is the shortest start of the ID, from what a list shows, that no
// other listed file shares; the whole ID when none is.
func (id offerID) start(all []offerID) string {
	for n := shownOfferID; n < len(id); n++ {
		if id[:n].startsOne(all) {
			return string(id[:n])
		}
	}
	return string(id)
}

func (id offerID) startsOne(all []offerID) bool {
	n := 0
	for _, other := range all {
		if strings.HasPrefix(string(other), string(id)) {
			n++
		}
	}
	return n == 1
}

// hex: an ID a completion may put on the line. A sender chooses a
// received file's ID; only lower-case hex is ever offered.
func (id offerID) hex() bool {
	return id != "" && strings.Trim(string(id), "0123456789abcdef") == ""
}

// sendCompletions complete /file send's path from the folder being typed,
// and, after the path, an @ to the agents of the machine whose tab this is.
func (m *Model) sendCompletions(l argLine) []string {
	switch {
	case !m.sendsHere():
		return nil
	case tagsAgent(l):
		return m.mentionCompletions(l, m.sendAgents)
	}
	return m.pathChoices(sendPathOf(l))
}

// tagsAgent: the word being typed on a send line is an @agent after the
// path.
func tagsAgent(l argLine) bool {
	return len(l.words) > 1 && strings.HasPrefix(l.current, "@")
}

// typesPath: the line is typing the path of a file to send, where send
// runs.
func (m *Model) typesPath(l argLine) bool {
	return firstWord(l) == "send" && m.sendsHere() && !tagsAgent(l)
}

// sendAgents are the agents the machine whose tab this is shares.
func (m *Model) sendAgents(fragment string) []string {
	t := m.contacts.threads[m.conv.selected.contact]
	if t == nil {
		return nil
	}
	shared := slices.Clone(t.directory)
	slices.Sort(shared)
	return withPrefix(shared, fragment)
}

// sendPath is the path a send line is typing: its folder, with its last
// slash, what follows it, and where in the folder the word being typed
// starts (past its end when that word starts inside the fragment).
type sendPath struct {
	dir, fragment string
	word          int
}

func sendPathOf(l argLine) sendPath {
	path := afterWord(l.rest)
	cut := strings.LastIndex(path, "/") + 1
	return sendPath{dir: path[:cut], fragment: path[cut:], word: len(path) - len(l.current)}
}

// folder is a folder's path as the chat reads it.
type folder string

// folder is the folder the typed one names: none is the chat's own, and
// ~/ the home folder. It is read as typed, never cleaned: "link/../" is
// the folder above where the link points, as the send itself opens it.
func (p sendPath) folder() folder {
	if p.dir == "" {
		return "."
	}
	dir := expandHome(p.dir)
	if len(dir) > 1 {
		dir = strings.TrimSuffix(dir, "/")
	}
	return folder(dir)
}

// wholeFragment: a choice replaces the whole fragment, so it may differ
// from it in case.
func (p sendPath) wholeFragment() bool { return p.word <= len(p.dir) }

// choice is what an entry puts on the line in place of the word being
// typed, and its own name as the picker shows it. A folder ends in "/".
func (p sendPath) choice(e dirEntry) (item, name string) {
	name = e.shown()
	return (p.dir + name)[p.word:], name
}

// shown is the entry's name as the picker shows it: a folder ends in "/".
func (e dirEntry) shown() string {
	if e.dir {
		return e.name + "/"
	}
	return e.name
}

// offers: the entry can be shown, and sent as it is.
func (p sendPath) offers(e dirEntry) bool { return p.shows(e) && p.sendable(e) }

// sendable: the command reads the path the entry makes exactly as it is.
// A name whose last words are @words would be sent as a shorter path to
// those agents, and a space at either end would be dropped, so neither is
// ever offered; nor is anything under a folder typed that way.
func (p sendPath) sendable(e dirEntry) bool {
	full := p.dir + e.shown()
	path, to := splitTagged(full)
	return len(to) == 0 && path == full && strings.TrimLeft(full, " \t") == full
}

// starts: the entry starts as the fragment does.
func (p sendPath) starts(e dirEntry) bool { return strings.HasPrefix(e.name, p.fragment) }

// startsAnyCase: it does, whatever the case of either.
func (p sendPath) startsAnyCase(e dirEntry) bool {
	return len(e.name) >= len(p.fragment) && strings.EqualFold(e.name[:len(p.fragment)], p.fragment)
}

// shows: a dotfile shows only for a fragment starting with a dot, and a
// name the terminal can't show plainly never does.
func (p sendPath) shows(e dirEntry) bool {
	if strings.HasPrefix(e.name, ".") && !strings.HasPrefix(p.fragment, ".") {
		return false
	}
	return safe(e.name) == e.name
}

// pathChoices complete a path from its folder's entries, once read: each
// choice replaces the word being typed, so a name with spaces completes
// from its last one.
func (m *Model) pathChoices(p sendPath) []string {
	line := m.compose.cmd
	read := line.files.dirs[p.folder()]
	if !read.done || p.word < 0 {
		return nil
	}
	line.files.paths = map[string]string{}
	var out []string
	for _, e := range append(p.moves(read.entries != nil), p.matching(read.entries)...) {
		item, name := p.choice(e)
		line.files.paths[item] = name
		out = append(out, item)
	}
	return out
}

// moves are the ways out of the folder offered before its entries, while
// nothing of a name is typed yet: up to its parent, and from the chat's
// own folder also to the top of the disk and the home folder. Any folder
// can then be reached by picking alone (the chat may start in a folder
// with little in it, as a sandbox's home is). A folder that can't be
// read offers none.
func (p sendPath) moves(readable bool) []dirEntry {
	if p.fragment != "" || !readable {
		return nil
	}
	var out []dirEntry
	if p.dir == "" {
		out = append(out, dirEntry{name: "", dir: true}, dirEntry{name: "~", dir: true})
	}
	if p.folder() != "/" {
		out = append(out, dirEntry{name: "..", dir: true})
	}
	return out
}

// matching are the entries starting with the fragment; when none does and
// the whole fragment is replaced, those that do whatever their case.
func (p sendPath) matching(entries []dirEntry) []dirEntry {
	exact := p.entries(entries, p.starts)
	if len(exact) > 0 || !p.wholeFragment() {
		return exact
	}
	return p.entries(entries, p.startsAnyCase)
}

func (p sendPath) entries(entries []dirEntry, starts func(dirEntry) bool) []dirEntry {
	var out []dirEntry
	for _, e := range entries {
		if len(out) == pathChoicesMax {
			break
		}
		if starts(e) && p.offers(e) {
			out = append(out, e)
		}
	}
	return out
}

// fileChoicesMsg is the list of files a /file line asked for.
type fileChoicesMsg struct {
	read fileRead
	line *commandLine
	list *protocol.FilesResult
	err  error
}

// fileDirMsg is a folder's entries a /file send line asked for.
type fileDirMsg struct {
	line    *commandLine
	dir     folder
	entries []dirEntry
}

// fileChoiceReads asks, outside Update, for what the /file line being
// typed offers and hasn't asked for yet: the list of files, once, and the
// folder its send path is in. Pasted command names read nothing.
func (m *Model) fileChoiceReads() tea.Cmd {
	l, ok := m.fileLineTyped()
	if !ok {
		return nil
	}
	line := m.compose.cmd
	return tea.Batch(m.readFileList(line), m.readSendDir(line, asEntered(l)))
}

// asEntered is the line as Enter reads it: a word typed in full counts
// before its space, so its choices are read by the time Enter asks.
func asEntered(l argLine) argLine {
	entered, _ := splitArgLine(l.name + " " + strings.TrimRight(l.rest, " ") + " ")
	return entered
}

// fileLineTyped is the /file line being typed, where files can move and
// the command's name was typed.
func (m *Model) fileLineTyped() (argLine, bool) {
	line := m.compose.cmd
	if line == nil || !m.hasFiles() {
		return argLine{}, false
	}
	l, ok := splitArgLine(line.input.Value())
	return l, ok && l.name == "file" && line.trusted()
}

func (m *Model) readFileList(line *commandLine) tea.Cmd {
	if line.files.asked {
		return nil
	}
	line.files.asked = true
	read := m.fileReadID()
	ctx, f := m.ctx, m.opts.Files
	return func() tea.Msg {
		res, err := f.Do(ctx, protocol.FilesRequest{Op: protocol.FilesList})
		return fileChoicesMsg{read: read, line: line, list: res, err: err}
	}
}

func (m *Model) readSendDir(line *commandLine, l argLine) tea.Cmd {
	if !m.typesPath(l) {
		return nil
	}
	dir := sendPathOf(l).folder()
	if _, asked := line.files.dirs[dir]; asked {
		return nil
	}
	if line.files.dirs == nil {
		line.files.dirs = map[folder]dirRead{}
	}
	line.files.dirs[dir] = dirRead{}
	return func() tea.Msg { return fileDirMsg{line: line, dir: dir, entries: dir.entries()} }
}

// entries are the folder's entries by name, whatever their case; none for
// one that can't be read. A link to a folder is a folder.
func (dir folder) entries() []dirEntry {
	f, err := os.Open(string(dir))
	if err != nil {
		return nil
	}
	defer f.Close()
	read, _ := f.ReadDir(dirEntriesMax)
	out := make([]dirEntry, 0, len(read))
	for _, e := range read {
		out = append(out, dirEntry{name: e.Name(), dir: dir.holdsFolder(e)})
	}
	slices.SortFunc(out, func(a, b dirEntry) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), cmp.Compare(a.name, b.name))
	})
	return out
}

func (dir folder) holdsFolder(e os.DirEntry) bool {
	if e.Type()&os.ModeSymlink == 0 {
		return e.IsDir()
	}
	info, err := os.Stat(string(dir) + "/" + e.Name()) // as typed: never cleaned through a link's ..
	return err == nil && info.IsDir()
}

// fileUpdate takes what a file operation or a /file line's read answered.
func (m *Model) fileUpdate(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case *fileTick:
		return m.fileWake(msg)
	case filePolled:
		return m.filesPolled(msg)
	case fileDoneMsg:
		return m.fileDone(msg)
	case fileChoicesMsg:
		m.fileChoicesRead(msg)
	case fileDirMsg:
		m.fileDirRead(msg)
	}
	return nil
}

// fileChoicesRead takes the list a /file line asked for. The line still
// open gets its choices; an Enter that was waiting for them is answered.
func (m *Model) fileChoicesRead(msg fileChoicesMsg) {
	m.acceptFiles(msg.read, msg.list, msg.err)
	line := m.compose.cmd
	if line == nil || line != msg.line {
		return
	}
	line.files.read = true
	waited := m.status == fileReading
	switch {
	case waited && msg.err != nil:
		m.status = "/file: " + safe(filexfer.Describe(msg.err))
	case waited:
		m.status = ""
		m.offerFileWord()
	}
}

// offerFileWord does what Enter did while the list was being read: it
// offers the files the line's word applies to, or says there are none.
func (m *Model) offerFileWord() {
	name, rest, _ := strings.Cut(strings.TrimSpace(m.compose.cmd.input.Value()), " ")
	if c, _ := lookupCommand(argument(name)); c.name == "file" {
		m.offersWord(c, argument(strings.TrimSpace(rest)))
	}
}

// fileDirRead takes a folder's entries for the send line still open.
func (m *Model) fileDirRead(msg fileDirMsg) {
	line := m.compose.cmd
	if line == nil || line != msg.line {
		return
	}
	line.files.dirs[msg.dir] = dirRead{entries: msg.entries, done: true}
	if !m.pickerDismissed() {
		m.refreshCommandPicker()
	}
}

// filePickLabel is a /file picker row: a word and what it does, a file
// with its name, size, machine and state, or a folder's entry by name.
func (m *Model) filePickLabel(item string) (string, bool) {
	l, ok := m.argumentLine()
	switch {
	case !ok || l.name != "file":
		return "", false
	case len(l.words) == 0:
		return fmt.Sprintf("  %-6s %s", safe(item), mutedStyle.Render(fileMenu[item])), true
	case l.words[0] == "send":
		name, ok := m.compose.cmd.files.paths[item]
		return "  " + safe(name), ok
	case len(l.words) == 1:
		return m.fileChoiceLabel(l, item)
	}
	return "", false
}

// fileChoiceLabel is a file's row, the IDs padded to line the names up.
func (m *Model) fileChoiceLabel(l argLine, item string) (string, bool) {
	choices := m.fileChoices(l.words[0])
	for _, c := range choices {
		if c.id == item {
			return fmt.Sprintf("  %-*s  %s", idWidth(choices), c.id, c.row), true
		}
	}
	return "", false
}

// idWidth is the longest ID among the choices.
func idWidth(choices []fileChoice) int {
	width := 0
	for _, c := range choices {
		width = max(width, len(c.id))
	}
	return width
}

// folderPicked: the choice is a folder on a send line, so the path goes
// on: no space follows it.
func (m *Model) folderPicked(item string) bool {
	if l, ok := m.fileLineTyped(); !ok || firstWord(l) != "send" {
		return false
	}
	return strings.HasSuffix(m.compose.cmd.files.paths[item], "/")
}

// fileMissing says what a /file line lacks when its own usage wouldn't:
// its path is a folder or still to type, the list is still being read,
// or no file fits its word. "" for any other line.
func (m *Model) fileMissing(arg argument) string {
	fields := strings.Fields(string(arg))
	switch {
	case folderArg(fields):
		return fileFolderNote
	case len(fields) == 2 && fields[0] == "save":
		return m.saveDestinationHint(fields[1])
	case len(fields) != 1:
		return ""
	case fields[0] == "send":
		return m.sendMissing()
	case !namesFile(fields[0]):
		return ""
	case !m.fileListRead():
		return fileReading
	}
	return fileNone[fields[0]]
}

func (m *Model) saveDestinationHint(id string) string {
	in, _, _ := filexfer.Find(m.files, id)
	if in != nil {
		if advice := checkAvailable(in, id); advice != nil {
			return m.trackFileAdvice(advice)
		}
	}
	return "type a path or folder, then press Enter to save"
}

// sendMissing says what a bare send lacks: its path, or the tab it runs
// in.
func (m *Model) sendMissing() string {
	if m.sendsHere() {
		return filePathNote
	}
	return fileTabNote
}

// folderArg: send's path, as the command would read it, ends as a folder
// does.
func folderArg(fields []string) bool {
	return len(fields) > 1 && fields[0] == "send" && strings.HasSuffix(fields[len(fields)-1], "/")
}

// fileListRead: the open command line has its list of files.
func (m *Model) fileListRead() bool {
	return m.compose.cmd == nil || m.compose.cmd.files.read
}

// fileSecondEnter: a send line a pick just completed doesn't send on the
// same Enter; the note says what the next one does. "" for any other.
func fileSecondEnter(arg argument) string {
	if fields := strings.Fields(string(arg)); len(fields) > 1 && fields[0] == "send" {
		return fileSendNote
	}
	return ""
}
