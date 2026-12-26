package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// /file (#640): send a file to a paired machine from its tab, list the
// files sent and received, and decide and save them. The chat reads and
// writes the files itself; the broker never opens a path named here, and
// a sender's file name is shown as data, never used as a path unless the
// person saves into a folder.

// FileTransfer moves files shared with paired machines; filexfer.Socket
// is the real one.
type FileTransfer interface {
	Offer(ctx context.Context, o filexfer.Offer, seal func(protocol.Message) string) (*protocol.FilesResult, error)
	Save(ctx context.Context, offerID, dest, name string) (string, *protocol.FilesResult, error)
	Do(ctx context.Context, r protocol.FilesRequest) (*protocol.FilesResult, error)
}

const fileUsage = "send PATH [@agent …] | list | save ID PATH | allow ID | deny ID | share ID @agent"

// panelFiles is /file list's panel.
const panelFiles = "files"

// shownOfferID is how much of an offer ID a list shows; any unique start
// of at least filexfer.MinPrefix names it.
const shownOfferID = 8

// fileArg checks /file's verb and how many words it takes.
func fileArg(a argument) error {
	fields := strings.Fields(string(a))
	if len(fields) == 0 {
		return errors.New("usage: /file " + fileUsage)
	}
	want, ok := fileVerbs[fields[0]]
	if !ok || !want.fits(len(fields)-1) {
		return errors.New("usage: /file " + fileUsage)
	}
	return nil
}

// wordRange is how many words a verb takes: at least, and at most (-1
// for any).
type wordRange [2]int

func (r wordRange) fits(n int) bool {
	switch {
	case n < r[0]:
		return false
	case r[1] < 0:
		return true
	}
	return n <= r[1]
}

// fileVerbs are the words each verb takes.
var fileVerbs = map[string]wordRange{
	"send": {1, -1}, "list": {0, 0}, "save": {2, -1}, "allow": {1, 1}, "deny": {1, 1}, "share": {2, 2},
}

// hasFiles: this chat can move files.
func (m *Model) hasFiles() bool { return m.opts.Files != nil }

func (m *Model) fileCommand(a argument) tea.Cmd {
	if !m.hasFiles() {
		m.status = "/file: this chat can't move files"
		return nil
	}
	fields := strings.Fields(string(a))
	switch fields[0] {
	case "send":
		return m.fileSend(afterWord(string(a)))
	case "list":
		view := &panel{kind: panelFiles}
		m.panel = view
		read := m.fileReadID()
		return m.fileRun("", func(ctx context.Context, f FileTransfer) fileDoneMsg {
			res, err := f.Do(ctx, protocol.FilesRequest{Op: protocol.FilesList})
			return fileDoneMsg{list: res, err: err, view: view, read: read}
		})
	case "save":
		return m.fileSave(fields[1], afterWord(afterWord(string(a))))
	case "share":
		return m.fileDecide(fields[1], "share", strings.TrimPrefix(fields[2], "@"))
	default:
		return m.fileDecide(fields[1], fields[0], "")
	}
}

// fileSend offers the file at the path to the paired machine whose tab
// is open: to the agents tagged, or to its person.
func (m *Model) fileSend(rest string) tea.Cmd {
	key := m.conv.selected
	if !key.isContact() || key.isHosted() {
		m.status = fileTabNote
		return nil
	}
	if m.opts.Seal == nil {
		m.status = "/file send: " + filexfer.ErrUnsigned.Error()
		return nil
	}
	path, to := splitTagged(rest)
	if strings.HasSuffix(path, "/") {
		m.status = fileFolderNote
		return nil
	}
	o := filexfer.Offer{Contact: key.contact, To: to}
	seal := m.opts.Seal
	m.status = "sending " + safe(filepath.Base(path)) + "…"
	return m.fileRun("", func(ctx context.Context, f FileTransfer) fileDoneMsg {
		o.Path = expandHome(typedPath(path).pasted()) // reads the disk: off Update
		res, err := f.Offer(ctx, o, seal)
		return fileDoneMsg{done: "sent " + filepath.Base(path) + offeredState(res), err: m.sendProblem(err, path)}
	})
}

// afterWord is s after its first word and the spaces that follow it:
// what is left is kept exactly, so a path keeps its own spaces.
func afterWord(s string) string {
	s = strings.TrimLeft(s, " \t")
	i := strings.IndexAny(s, " \t")
	if i < 0 {
		return ""
	}
	return strings.TrimLeft(s[i:], " \t")
}

// splitTagged is the path and the agents tagged after it: the trailing
// @words, and before them the path exactly as typed, spaces and all.
func splitTagged(rest string) (string, []string) {
	path := strings.TrimRight(rest, " \t")
	var to []string
	for {
		i := strings.LastIndexAny(path, " \t")
		agent, ok := typedPath(path).tagAt(i)
		if !ok {
			break
		}
		to = append([]string{agent}, to...)
		path = strings.TrimRight(path[:i], " \t")
	}
	return path, to
}

// taggedWord is the agent an @word tags.
func taggedWord(word string) (string, bool) {
	agent, ok := strings.CutPrefix(word, "@")
	return agent, ok && agent != ""
}

// expandHome reads a leading ~/ as the home folder.
func expandHome(path string) string {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return strings.TrimSuffix(home, "/") + "/" + rest // as typed: never cleaned through a link's ..
}

// offeredState is what became of an offer: waiting to be allowed or out.
func offeredState(res *protocol.FilesResult) string {
	if res == nil || len(res.Offered) == 0 {
		return ""
	}
	return " (" + res.Offered[0].State + ")"
}

// fileSave writes a received, verified file to the path, or into the
// folder the path names.
func (m *Model) fileSave(prefix, dest string) tea.Cmd {
	dest = expandHome(dest)
	target := listedTarget(m.files, prefix)
	return m.fileRun("saving…", func(ctx context.Context, f FileTransfer) fileDoneMsg {
		in, _, err := target.findOffer(ctx, f, prefix)
		if err != nil {
			return fileDoneMsg{err: err}
		}
		if advice := checkAvailable(in, prefix); advice != nil {
			return fileDoneMsg{advice: advice}
		}
		path, _, err := f.Save(ctx, in.OfferID, dest, in.Label)
		return fileDoneMsg{done: "saved " + path, err: err}
	})
}

// fileDecide allows or denies a file, or shares a received one with an
// agent here: an agent's file waiting to go, or a received one waiting
// to be fetched.
func (m *Model) fileDecide(prefix, verb, agent string) tea.Cmd {
	target := listedTarget(m.files, prefix)
	return m.fileRun("", func(ctx context.Context, f FileTransfer) fileDoneMsg {
		in, out, err := target.findOffer(ctx, f, prefix)
		if err != nil {
			return fileDoneMsg{err: err}
		}
		if verb == "share" && in != nil {
			if advice := checkAvailable(in, prefix); advice != nil {
				return fileDoneMsg{advice: advice}
			}
		}
		r, err := filexfer.Decision(verb, in, out)
		if err != nil {
			return fileDoneMsg{err: err}
		}
		r.Agent = agent
		res, err := f.Do(ctx, r)
		return fileDoneMsg{done: fileDecisionText(verb, res), err: err}
	})
}

func fileDecisionText(verb string, res *protocol.FilesResult) string {
	if verb == "allow" && hasIncoming(res) {
		f := res.Incoming[0]
		if f.State == "fetching" {
			return "allowed · /file list shows progress"
		}
		if verifiedFile(f) {
			return "ready to save · /file save " + f.OfferID + " PATH"
		}
	}
	return verb + ": " + decidedState(res)
}

func hasIncoming(res *protocol.FilesResult) bool {
	return res != nil && len(res.Incoming) > 0
}

// decidedState is the state the file is in now.
func decidedState(res *protocol.FilesResult) string {
	switch {
	case res == nil:
		return "done"
	case len(res.Offered) > 0:
		return res.Offered[0].State
	case len(res.Incoming) > 0:
		return res.Incoming[0].State
	}
	return "done"
}

// findOffer is the one file, received or sent, whose ID starts with
// prefix, as the broker lists them now.
func (target fileTarget) findOffer(ctx context.Context, f FileTransfer, prefix string) (*protocol.IncomingFileView, *protocol.OfferedFileView, error) {
	res, err := f.Do(ctx, protocol.FilesRequest{Op: protocol.FilesList})
	if err != nil {
		return nil, nil, err
	}
	in, out, err := filexfer.Find(res, prefix)
	if err != nil {
		return nil, nil, err
	}
	if target.id != "" && target != targetOf(in, out) {
		return nil, nil, errors.New(fileChanged)
	}
	return in, out, nil
}

// fileDoneMsg is a file operation's outcome, done outside Update so disk
// and socket latency never stall input.
type fileDoneMsg struct {
	advice *fileAdvice
	view   *panel
	read   fileRead
	done   string
	list   *protocol.FilesResult
	err    error
}

// fileRun runs op on the chat's file transfer, saying status meanwhile.
func (m *Model) fileRun(status string, op func(context.Context, FileTransfer) fileDoneMsg) tea.Cmd {
	if status != "" {
		m.status = status
	}
	ctx, f := m.ctx, m.opts.Files
	return func() tea.Msg { return op(ctx, f) }
}

func (m *Model) fileDone(msg fileDoneMsg) tea.Cmd {
	if msg.advice != nil {
		m.status = m.trackFileAdvice(msg.advice)
		return nil
	}
	if msg.view != nil {
		m.acceptFiles(msg.read, msg.list, msg.err)
		if msg.view == m.panel && msg.err != nil {
			m.status = "/file: " + safe(filexfer.Describe(msg.err))
		}
		return m.scheduleFiles()
	}
	if msg.err != nil {
		m.status = "/file: " + safe(filexfer.Describe(msg.err))
		return nil
	}
	m.status = safe(msg.done)
	m.fileWatch.applied = m.fileReadID().serial
	return m.pollFiles()
}

// fileRows are /file list's panel: files received, then sent, each with
// the start of its ID that the other verbs take.
func (m *Model) fileRows() []string {
	rows := []string{titleStyle.Render("Files") + mutedStyle.Render("  s Save · a Allow · d Deny · h Share · Esc close")}
	res := m.files
	if m.fileWatch.failed {
		rows = append(rows, "  could not refresh files · retrying")
	}
	if res == nil && !m.fileWatch.failed {
		return append(rows, "  reading files…")
	}
	if res != nil && len(res.Incoming)+len(res.Offered) == 0 {
		rows = append(rows, "  no files sent or received")
	}
	if res != nil {
		ids := listedIDs(res)
		rows = append(rows, m.incomingRows(res.Incoming, ids)...)
		rows = append(rows, m.offeredRows(res.Offered, ids)...)
	}
	return append(rows, mutedStyle.Render("  /file save ID PATH · /file allow ID · /file deny ID · /file share ID @agent · /file send PATH in a machine's tab"))
}

func (m *Model) incomingRows(files []protocol.IncomingFileView, ids []offerID) []string {
	if len(files) == 0 {
		return nil
	}
	rows := []string{"  Received"}
	for _, f := range files {
		rows = append(rows, "    "+displayOfferID(f.OfferID, ids)+"  "+m.incomingWords(f))
	}
	return rows
}

// incomingWords describe a received file: its name, size, machine and
// state, and what was done with it.
func (m *Model) incomingWords(f protocol.IncomingFileView) string {
	row := fmt.Sprintf("%s · %s · from %s", m.fileStage(f), safe(f.Label), safe(m.contactLabelOf(contactKey(f.Contact))))
	if f.Exec {
		row += " · executable"
	}
	if len(f.Released) > 0 {
		row += " · shared with " + safe(strings.Join(slices.Sorted(slices.Values(f.Released)), ", "))
	}
	return row + reasonText(f.Reason)
}

func (m *Model) offeredRows(files []protocol.OfferedFileView, ids []offerID) []string {
	if len(files) == 0 {
		return nil
	}
	rows := []string{"  Sent"}
	for _, f := range files {
		rows = append(rows, "    "+displayOfferID(f.OfferID, ids)+"  "+m.offeredWords(f))
	}
	return rows
}

// offeredWords describe a file sent: its name, size, machine, the agent
// that offered it and its state.
func (m *Model) offeredWords(f protocol.OfferedFileView) string {
	from := ""
	if f.From != "" {
		from = " · by @" + safe(f.From)
	}
	return fmt.Sprintf("%s · %s · to %s%s · %s", safe(f.Label), sizeWords(f.Size), safe(m.contactLabelOf(contactKey(f.Contact))), from, safe(f.State))
}

func reasonText(reason string) string {
	if reason == "" {
		return ""
	}
	return " (" + safe(reason) + ")"
}
