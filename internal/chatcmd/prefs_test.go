package chatcmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheSidebarChoiceIsKeptBetweenRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairtask", "chat.json")
	if !sidebarWanted(path) {
		t.Fatal("no file isn't the sidebar")
	}
	keepSidebar(path, false)
	if sidebarWanted(path) {
		t.Fatal("turned off, the sidebar comes back")
	}
	keepSidebar(path, true)
	if !sidebarWanted(path) {
		t.Fatal("turned on, the sidebar doesn't stay")
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !sidebarWanted(path) {
		t.Fatal("an unreadable file isn't the default")
	}
}
