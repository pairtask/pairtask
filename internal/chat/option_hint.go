package chat

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// The Option key on a Mac. Alt+N opens nav item N, but a Mac terminal
// types a character for Option+N unless it is set to send Option as Alt
// (Siamion, 2026-12-15: "it prints a special symbol"). The chat can't
// tell a wanted ¡ from a missed Alt+1, so it changes nothing: the
// character is typed as always, and once a session, in an empty draft,
// the status line says what happened and how to get the shortcut.

// optionDigits are what a Mac's US keyboard types for Option+1..9.
var optionDigits = map[string]int{"¡": 1, "™": 2, "£": 3, "¢": 4, "∞": 5, "§": 6, "¶": 7, "•": 8, "ª": 9}

// optionHint asks, once, whether the key just typed was meant as
// Option+N: the terminal can't say which key made the character, and
// the same one can be typed on purpose on any keyboard.
func (m *Model) optionHint(msg tea.KeyPressMsg) {
	n, typed := optionDigits[msg.Text]
	if !typed || m.optionHinted {
		return
	}
	if !m.compose.draftEmpty() {
		return // in the middle of a text it is a character someone meant
	}
	m.optionHinted = true
	m.status = fmt.Sprintf("Trying Option+%d? A terminal that types a character for it never sends Alt. Use /jump %d, or turn on \"Use Option as Meta key\" in the terminal's settings.", n, n)
}
