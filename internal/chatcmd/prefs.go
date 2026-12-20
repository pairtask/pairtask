package chatcmd

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/pairtask/pairtask/internal/buildinfo"
)

// The chat's preferences and the last installed release it opened. A file
// that can't be read is no preference; one that can't be written leaves
// the choice for this run only.

type chatPrefs struct {
	Release      string `json:"release,omitempty"`
	Sidebar      *bool  `json:"sidebar,omitempty"`
	SidebarWidth int    `json:"sidebar_width,omitempty"` // as the divider was last dragged
}

// A first launch establishes the baseline. Even a release without notes
// advances it, so a later one cannot announce a skipped version.
func openedRelease(path, version string) bool {
	current := buildinfo.ReleaseNumber(version)
	if current == 0 || path == "" {
		return false
	}
	old, _ := readChatPrefs(path)
	if old.Release == version {
		return false
	}
	// Without a saved marker, every launch would cover the chat again.
	// /version works independently of these preferences.
	if !keepChatPrefs(path, func(p *chatPrefs) { p.Release = version }) {
		return false
	}
	previous := buildinfo.ReleaseNumber(old.Release)
	return previous > 0 && current > previous
}

// chatPrefsPath is <user config dir>/pairtask/chat.json.
func chatPrefsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "pairtask", "chat.json")
}

// sidebarWanted: the sidebar unless the file says it was turned off.
func sidebarWanted(path string) bool {
	p, ok := readChatPrefs(path)
	if !ok || p.Sidebar == nil {
		return true
	}
	return *p.Sidebar
}

// readChatPrefs is the file's preferences, if it can be read.
func readChatPrefs(path string) (chatPrefs, bool) {
	var p chatPrefs
	b, err := os.ReadFile(path)
	if err != nil {
		return p, false
	}
	return p, json.Unmarshal(b, &p) == nil
}

// sidebarWidthWanted is the width the divider was last dragged to, 0 for
// the default.
func sidebarWidthWanted(path string) int {
	p, _ := readChatPrefs(path)
	return p.SidebarWidth
}

// keepSidebar writes the choice, keeping the rest of the file.
func keepSidebar(path string, on bool) {
	keepChatPrefs(path, func(p *chatPrefs) { p.Sidebar = &on })
}

// keepSidebarWidth writes the dragged width, keeping the rest.
func keepSidebarWidth(path string, width int) {
	keepChatPrefs(path, func(p *chatPrefs) { p.SidebarWidth = width })
}

// keepChatPrefs changes the file's preferences, replacing it whole.
func keepChatPrefs(path string, change func(*chatPrefs)) bool {
	if path == "" {
		return false
	}
	p, _ := readChatPrefs(path)
	change(&p)
	b, err := json.Marshal(p)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return false
	}
	return replaceFile(path, b) == nil
}

// replaceFile writes b to a fresh private file beside path, then renames
// it over path, so two chats writing at once never mix their bytes.
func replaceFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".chat-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // a no-op once renamed
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
