package chat

// ReleaseNotes comes from this chat's own build. Opened records the launch
// and reports whether to show the installed summary automatically.
type ReleaseNotes struct {
	Version string
	Lines   []string
	Opened  func() bool
}

const panelRelease = "release"

func (m *Model) openedRelease() {
	opened := m.opts.Release.Opened
	if opened == nil || !m.baseline || m.tooSmall() {
		return
	}
	// A panel opened during connection keeps its place. Only record the
	// launch once the summary can be shown, or /version already opened it.
	if m.panel != nil && m.panel.kind != panelRelease {
		return
	}
	m.opts.Release.Opened = nil
	if opened() && m.panel == nil {
		m.showRelease()
	}
}

func (m *Model) showRelease() {
	if len(m.opts.Release.Lines) != 0 {
		m.panel = &panel{kind: panelRelease}
	}
}

func (m *Model) releaseRows() []string {
	notes := m.opts.Release
	title := titleStyle.Render("What’s new in Pairtask " + safe(notes.Version))
	rows := []string{title + mutedStyle.Render("  (Esc closes)")}
	for _, line := range notes.Lines {
		rows = append(rows, "• "+safe(line))
	}
	return rows
}

func (m *Model) typingOverRelease() bool {
	if m.panel == nil || m.panel.kind != panelRelease {
		return false
	}
	m.panel = nil
	return true
}
