package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// The chat's own preferences, kept between runs: for now whether the
// conversations show in a sidebar (Ctrl+B), on unless turned off. A file
// that can't be read is no preference; one that can't be written leaves
// the choice for this run only.

type chatPrefs struct {
	Sidebar *bool `json:"sidebar,omitempty"`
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

// keepSidebar writes the choice, replacing the file whole.
func keepSidebar(path string, on bool) {
	if path == "" {
		return
	}
	b, err := json.Marshal(chatPrefs{Sidebar: &on})
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) != nil {
		return
	}
	_ = os.Rename(tmp, path)
}
