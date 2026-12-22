package chat

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// File status belongs to the offer. A quiet link can also mean this side
// waits to be dialed, so show a failure only when sync reports one.
func (m *Model) fileSync(contact string) protocol.ContactSyncView {
	if thread := m.contacts.threads[contact]; thread != nil && thread.loaded {
		return thread.sync
	}
	if c, ok := m.contact(contact); ok && c.Summary != nil {
		return c.Summary.Sync
	}
	return protocol.ContactSyncView{}
}

func (m *Model) fileDelay(contact string) string {
	s := m.fileSync(contact)
	if s.Live || s.FailingSince == nil {
		return ""
	}
	note := " · sync failing since " + s.FailingSince.Local().Format("15:04")
	if s.Dials {
		note += " · /pair check"
	}
	return note
}

// fileAmount is sizeWords without the parenthesized byte count, so both
// the offset and total fit in a picker row.
func fileAmount(n int64) string {
	amount, _, _ := strings.Cut(sizeWords(n), " (")
	return amount
}

func fileProgress(f protocol.IncomingFileView) string {
	switch {
	case f.Received == 0 && f.Size > 0:
		return "waiting for the first bytes · " + fileAmount(f.Size)
	case f.Received == f.Size:
		return "checking " + fileAmount(f.Size)
	}
	have, total := fileAmount(f.Received), fileAmount(f.Size)
	if have == total {
		return fmt.Sprintf("fetching %d of %d bytes", f.Received, f.Size)
	}
	return "fetching " + have + " of " + total
}

func (m *Model) fileStage(f protocol.IncomingFileView) string {
	switch f.State {
	case "fetching":
		return fileProgress(f) + m.fileDelay(f.Contact)
	case protocol.FileAwaiting:
		return "needs Allow · " + sizeWords(f.Size)
	case protocol.FileVerified:
		if !f.Saved {
			return "ready to save · " + sizeWords(f.Size)
		}
		return "saved · " + sizeWords(f.Size)
	}
	return safe(f.State) + " · " + sizeWords(f.Size)
}

// A completed command always checks a freshly resolved offer. A picker
// only needs the snapshot the operator is looking at.
func fileUnavailable(f *protocol.IncomingFileView, id string) string {
	if f == nil {
		return "that ID names a file you sent. Choose a received file to save"
	}
	switch f.State {
	case protocol.FileVerified:
		return ""
	case protocol.FileAwaiting:
		return "allow this file first · /file allow " + id
	case "fetching":
		return fileProgress(*f) + " · /file list shows progress"
	}
	return "file unavailable (" + safe(f.State) + ") · /file list"
}

// File advice in the footer follows the same offer as the panel. Keep
// its exact text so a refresh cannot overwrite a later command's result.
type fileAdvice struct {
	target       fileTarget
	prefix, text string
}

func checkAvailable(in *protocol.IncomingFileView, prefix string) *fileAdvice {
	text := fileUnavailable(in, prefix)
	if text == "" {
		return nil
	}
	return &fileAdvice{targetOf(in, nil), prefix, text}
}

func (m *Model) trackFileAdvice(a *fileAdvice) string {
	m.fileWatch.advice = a
	if a == nil {
		return ""
	}
	return a.text
}

func (m *Model) refreshFileAdvice() {
	a := m.fileWatch.advice
	m.fileWatch.advice = nil
	if a == nil || a.text != m.status {
		return
	}
	if a.target.id == "" {
		return
	}
	in, _, _ := filexfer.Find(m.files, a.prefix)
	if a.target != targetOf(in, nil) {
		m.status = fileChanged
		return
	}
	m.status = m.trackFileAdvice(checkAvailable(in, a.prefix))
}

// A displayed prefix can be reused between listing and acting. Remember
// the whole ID, which side offered it and the machine it belongs to.
type fileTarget struct {
	id, contact string
	sent        bool
}

func targetOf(in *protocol.IncomingFileView, out *protocol.OfferedFileView) fileTarget {
	switch {
	case in != nil:
		return fileTarget{id: in.OfferID, contact: in.Contact}
	case out != nil:
		return fileTarget{id: out.OfferID, contact: out.Contact, sent: true}
	}
	return fileTarget{}
}

func listedTarget(list *protocol.FilesResult, prefix string) fileTarget {
	in, out, _ := filexfer.Find(list, prefix)
	return targetOf(in, out)
}

const fileChanged = "file changed · choose it again with /file list"

// Keep the selection while the person types a destination or names an agent.
func (m *Model) fileSelection(arg argument) error {
	if m.compose.cmd == nil {
		return nil
	}
	fields := strings.Fields(string(arg))
	if len(fields) < 2 || !namesFile(fields[0]) {
		return nil
	}
	pick := &m.compose.cmd.files
	if fields[1] == pick.prefix && listedTarget(m.files, pick.prefix) != pick.target {
		return errors.New(fileChanged)
	}
	return nil
}

// pickingFile returns the verb only while a file ID is being completed.
func (m *Model) pickingFile() string {
	l, ok := m.fileLineTyped()
	if !ok || len(l.words) != 1 {
		return ""
	}
	if namesFile(l.words[0]) {
		return l.words[0]
	}
	return ""
}

func (m *Model) holdFilePick(id string) bool {
	verb := m.pickingFile()
	if verb == "" {
		return false
	}
	in, out, err := filexfer.Find(m.files, id)
	if err != nil {
		m.status = "check this file again with /file list"
		return true
	}
	if verb == "save" {
		if advice := checkAvailable(in, id); advice != nil {
			m.status = m.trackFileAdvice(advice)
			return true
		}
	}
	line := &m.compose.cmd.files
	line.prefix, line.target = id, targetOf(in, out)
	return false
}

// A key on the list opens a command, keeping the decision and the path
// with the person. A sender's name is never inserted into the line.
func (m *Model) filesPanelKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	verb := map[string]string{"s": "save", "a": "allow", "d": "deny", "h": "share"}[msg.Text]
	if verb == "" {
		return nil, false
	}
	m.openCommandLine()
	m.compose.cmd.set("file " + verb + " ")
	m.refreshCommandPicker()
	return m.fileChoiceReads(), true
}

// The short ID printed beside a file must work even when two offers
// have the same first eight digits. Invalid IDs are never actionable.
func displayOfferID(id string, ids []offerID) string {
	if ref := offerID(id); ref.hex() {
		return ref.start(ids)
	}
	return "invalid ID"
}

func incomingNotice(f protocol.IncomingFileView) string {
	if f.Saved || !offerID(f.OfferID).hex() {
		return ""
	}
	switch f.State {
	case protocol.FileAwaiting:
		return "needs Allow"
	case protocol.FileVerified:
		return "ready to save"
	case "fetching":
		return "fetching"
	}
	return ""
}

// The footer is a single notice, independent of the draft and command
// result. The list is the place to see each file and decide what to do.
func (m *Model) fileReminder() string {
	if !hasIncoming(m.files) || m.filesPanelOpen() {
		return ""
	}
	var one protocol.IncomingFileView
	var state string
	count := 0
	for _, f := range m.files.Incoming {
		if notice := incomingNotice(f); notice != "" {
			one, state = f, notice
			count++
		}
	}
	switch count {
	case 0:
		return ""
	case 1:
		from := safe(m.contactLabelOf(contactKey(one.Contact)))
		return state + " · from " + from + " · " + safe(one.Label) + " · /file list"
	}
	return fmt.Sprintf("%d files waiting · /file list", count)
}

// The shortcut never takes over a command or a pending decision.
func (m *Model) fileShortcutAvailable() bool {
	if !m.filesReady() || m.compose.cmd != nil {
		return false
	}
	if m.consent != nil || m.consentOpening != "" {
		return false
	}
	return !m.confirming() && m.unpair.card == nil
}

// The last columns stay a visible, clickable shortcut even if a long
// message or filename would otherwise push the notice out of the footer.
func (m *Model) fileButton() string {
	if !m.fileShortcutAvailable() {
		return ""
	}
	notice := m.fileReminder()
	if notice == "" {
		return ""
	}
	label := "F2 Files"
	reserve := max(18, ansi.StringWidth(m.statusLine())+3)
	limit := m.width - reserve
	if limit <= len(label)+3 {
		return bandCmd.Render(label)
	}
	return bandCmd.Render(ansi.Truncate(label+" · "+notice, limit, "…"))
}

func (m *Model) fileButtonAt(x, y int) bool {
	if y != m.height-1 || m.tooSmall() {
		return false
	}
	if x < 0 || x >= m.termWidth {
		return false
	}
	return x >= m.termWidth-ansi.StringWidth(m.fileButton())
}

func (m *Model) toggleFiles() tea.Cmd {
	if !m.fileShortcutAvailable() {
		return nil
	}
	if m.filesPanelOpen() {
		m.panel = nil
		return nil
	}
	return m.fileCommand("list")
}

func fetchingCount(files []protocol.IncomingFileView) int {
	count := 0
	for _, f := range files {
		if f.State == "fetching" && offerID(f.OfferID).hex() {
			count++
		}
	}
	return count
}

func (m *Model) saveHint(l argLine) string {
	if len(l.words) != 1 || l.words[0] != "save" {
		return ""
	}
	if !hasIncoming(m.files) {
		return ""
	}
	pending := fetchingCount(m.files.Incoming)
	switch pending {
	case 0:
		return ""
	case 1:
		return "1 file is fetching · save after verification"
	}
	return fmt.Sprintf("%d files are fetching · save after verification", pending)
}
