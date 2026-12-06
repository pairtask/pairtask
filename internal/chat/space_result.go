package chat

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// panelSpace shows a space command's text in full: an invite link, the
// join requests, what /leave would take. It lives only in the open panel:
// never in history, never sent, gone on Esc, a tab switch or a reconnect.
const panelSpace = "space result"

func (m *Model) showSpaceResult(d SpaceActionDone) {
	m.panel = &panel{kind: panelSpace, id: d.Request.Space, code: d.Text, copy: copyable(d)}
	if d.Request.Verb == "leave" {
		t, _ := m.spaceTab(d.Request.Space)
		m.spaceAction.leave = leavePermit{space: d.Request.Space, gen: t.rosterGen}
	}
	m.status = ""
}

// copyable is what "c" copies: an invite's link alone, else nothing.
func copyable(d SpaceActionDone) string {
	if d.Request.Verb != "invite" {
		return ""
	}
	for _, l := range strings.Split(d.Text, "\n") {
		if l = strings.TrimSpace(l); strings.Contains(l, "://") {
			return l
		}
	}
	return ""
}

func (m *Model) spaceResultRows() []string {
	hint := "  (Esc closes)"
	if m.panel.copy != "" {
		hint = "  (c copies the link · Esc closes)"
	}
	rows := []string{titleStyle.Render(m.spaceTitle(m.panel.id)) + mutedStyle.Render(hint)}
	for _, l := range strings.Split(m.panel.code, "\n") {
		rows = append(rows, safe(strings.TrimRight(l, " ")))
	}
	if m.spaceAction.leave.space == m.panel.id {
		rows = append(rows, "", "To leave, type /leave "+safe(m.spaceName(m.panel.id))+". Direct pairings stay.")
	}
	return rows
}

// spacePanelCopy copies an invite's link, and only when asked with "c".
func (m *Model) spacePanelCopy() tea.Cmd {
	if m.panel == nil || m.panel.kind != panelSpace || m.panel.copy == "" {
		return nil
	}
	m.status = "Invite link copied"
	return tea.SetClipboard(m.panel.copy)
}

func init() { panelBuilders[panelSpace] = (*Model).spaceResultRows }
