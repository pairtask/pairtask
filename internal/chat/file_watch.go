package chat

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// File metadata uses a separate socket. Keep at most one background read
// active per connection. A later manual read or decision supersedes it.
type fileWatch struct {
	advice        *fileAdvice
	next, applied uint64
	poll          *fileRead
	timer         *fileTick
	failed        bool
}

type fileRead struct{ gen, serial uint64 }
type fileTick struct{ gen uint64 }
type filePolled struct {
	read *fileRead
	list *protocol.FilesResult
	err  error
}

func (m *Model) filesPanelOpen() bool {
	return m.panel != nil && m.panel.kind == panelFiles
}

func (m *Model) fileReadID() fileRead {
	m.fileWatch.next++
	return fileRead{m.gen, m.fileWatch.next}
}

func (m *Model) acceptFiles(id fileRead, list *protocol.FilesResult, err error) {
	w := &m.fileWatch
	if id.gen != m.gen || id.serial < w.applied {
		return
	}
	w.applied = id.serial
	w.failed = err != nil || list == nil
	if !w.failed {
		before := m.files
		m.files = list
		m.refreshFileAdvice()
		m.refreshFilePicker(before)
	}
}

func (m *Model) filesReady() bool {
	return m.ready() && m.hasFiles()
}

func (m *Model) pollFiles() tea.Cmd {
	w := &m.fileWatch
	if !m.filesReady() {
		return nil
	}
	if w.poll != nil && w.poll.gen == m.gen {
		return nil
	}
	id := m.fileReadID()
	w.poll, w.timer = &id, nil
	ctx, f := m.ctx, m.opts.Files
	return func() tea.Msg {
		bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		list, err := f.Do(bounded, protocol.FilesRequest{Op: protocol.FilesList})
		return filePolled{&id, list, err}
	}
}

// Only the active timer can start a read. Opening the files panel
// supersedes a slower timer, as does a new connection.
func (m *Model) fileWake(tick *fileTick) tea.Cmd {
	if tick == nil || tick != m.fileWatch.timer {
		return nil
	}
	if tick.gen != m.gen {
		return nil
	}
	return m.pollFiles()
}

func (m *Model) scheduleFiles() tea.Cmd {
	if !m.filesReady() {
		return nil
	}
	tick := &fileTick{m.gen}
	m.fileWatch.timer = tick
	delay := 12 * time.Second
	if !m.fileWatch.failed && m.watchingTransfer() {
		delay = 2 * time.Second
	}
	return tea.Tick(delay, func(time.Time) tea.Msg { return tick })
}

func (m *Model) watchingTransfer() bool {
	if m.filesPanelOpen() {
		return true
	}
	if m.files == nil {
		return false
	}
	return slices.ContainsFunc(m.files.Incoming, func(f protocol.IncomingFileView) bool { return f.State == "fetching" })
}

func (m *Model) filesPolled(msg filePolled) tea.Cmd {
	w := &m.fileWatch
	if msg.read == nil || msg.read != w.poll {
		return nil
	}
	if msg.read.gen != m.gen {
		return nil
	}
	w.poll = nil
	if !m.filesReady() {
		return nil
	}
	m.acceptFiles(*msg.read, msg.list, msg.err)
	return m.scheduleFiles()
}

// Preserve the highlighted file across reordering. Losing a choice must
// never silently select a different file for Allow, Deny, Save or Share.
func (m *Model) refreshFilePicker(before *protocol.FilesResult) {
	if m.pickingFile() == "" || m.pickerDismissed() {
		return
	}
	var selected string
	if p := m.compose.openPicker(PickerArgument); p != nil {
		selected = p.items[p.selected]
	}
	m.refreshCommandPicker()
	if selected == "" || m.restoreFilePick(before, selected) {
		return
	}
	value := m.compose.cmd.input.Value()
	m.compose.picker, m.compose.cmd.dismissed = nil, &value
	m.status = "file choices changed · press Enter to check the list"
}

func (m *Model) restoreFilePick(before *protocol.FilesResult, prefix string) bool {
	target := listedTarget(before, prefix)
	if target.id == "" || target != listedTarget(m.files, prefix) {
		return false
	}
	p := m.compose.openPicker(PickerArgument)
	if p == nil {
		return false
	}
	i := slices.Index(p.items, prefix)
	if i < 0 {
		return false
	}
	p.selected = i
	return true
}
