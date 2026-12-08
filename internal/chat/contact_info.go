package chat

import tea "charm.land/bubbletea/v2"

// infoCommand shows what the open conversation's header leaves out (the
// home desktop, 2026-12-08): a paired machine's full identity.
func (m *Model) infoCommand(argument) tea.Cmd {
	key := m.conv.selected
	if !key.isContact() {
		m.status = "/info: open a paired machine's conversation"
		return nil
	}
	m.status = safe(m.contactLabelOf(key)) + " · identity " + safe(key.contact)
	return nil
}
