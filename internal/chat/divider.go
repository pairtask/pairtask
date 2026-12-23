package chat

import tea "charm.land/bubbletea/v2"

// The sidebar's divider can be dragged (Siamion, 2026-12-09): a press on
// its column starts the drag, motion moves it, and the release keeps the
// width for the next run. Its bounds always leave the conversation room.

// mouse routes the pointer: the wheel scrolls; a press, a drag and a
// release move the divider or select the conversation's text.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		return m.wheel(msg)
	case tea.MouseClickMsg:
		return m.mouseDown(msg.Mouse())
	case tea.MouseMotionMsg:
		return m.mouseDrag(msg.Mouse())
	case tea.MouseReleaseMsg:
		return m.mouseUp(msg.Mouse())
	}
	return nil
}

// mouseDown starts a divider drag when the left button presses on it,
// else a selection of the conversation's text.
func (m *Model) mouseDown(ms tea.Mouse) tea.Cmd {
	switch {
	case ms.Button != tea.MouseLeft:
	case m.onDivider(ms.X):
		m.dragging = true
	case m.overSidebar(ms.X):
		return m.sidebarClick(ms.Y)
	case m.goTo != nil && m.inTranscript(ms):
		return m.goToClick(ms.Y)
	case m.fileButtonAt(ms.X, ms.Y):
		return m.toggleFiles()
	case m.inTranscript(ms):
		m.sel = &selection{from: point{ms.X, ms.Y}, to: point{ms.X, ms.Y}}
	}
	return nil
}

// mouseDrag moves the divider while it is held, or the selection's end.
func (m *Model) mouseDrag(ms tea.Mouse) tea.Cmd {
	switch {
	case m.dragging:
		m.setNavWidth(ms.X + 1)
	case m.sel != nil:
		m.sel.to = m.clampToChat(ms)
	}
	return nil
}

// mouseUp ends a drag and keeps the width, or copies the selection.
func (m *Model) mouseUp(ms tea.Mouse) tea.Cmd {
	if m.sel != nil {
		m.sel.to = m.clampToChat(ms)
		return m.copySelection()
	}
	if !m.dragging {
		return nil
	}
	m.dragging = false
	m.setNavWidth(ms.X + 1)
	if m.opts.SidebarWidthChanged != nil {
		m.opts.SidebarWidthChanged(m.navWidth)
	}
	return nil
}

// onDivider: x is the sidebar's rule.
func (m *Model) onDivider(x int) bool {
	return m.sidebarShown() && x == m.sidebarCols()-1
}

// setNavWidth sets the column's width within its bounds and lays the
// screen out again.
func (m *Model) setNavWidth(w int) {
	m.navWidth = max(sidebarMin, min(w, m.termWidth-chatMinWidth))
	m.resize(tea.WindowSizeMsg{Width: m.termWidth, Height: m.height})
}
