package chatcmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhatsNewUsesTheLastInstalledReleaseIncludingHotfixesAndSkips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairtask", "chat.json")
	keepSidebar(path, false)
	keepSidebarWidth(path, 44)
	for _, step := range []struct {
		version string
		updated bool
	}{
		{"v999", false}, {"v999", false}, {"v1002", true}, {"v1002", false}, {"dev", false},
		{"v1002.1", true}, {"v1002.1", false}, {"v1002.12", true}, {"v1002.2", false}, {"v1003", true},
	} {
		if got := openedRelease(path, step.version); got != step.updated {
			t.Errorf("open %s = %v, want %v", step.version, got, step.updated)
		}
	}
	if sidebarWanted(path) || sidebarWidthWanted(path) != 44 {
		t.Fatal("recording a release changed the sidebar")
	}
	if openedRelease("", "v1003") {
		t.Fatal("missing preferences do not prove an upgrade")
	}
}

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
