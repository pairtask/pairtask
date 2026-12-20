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

func TestWhatsNewUnwritablePreferencesDoNotInterruptEveryLaunch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chat.json")
	openedRelease(path, "v999")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if probe, err := os.CreateTemp(dir, "probe"); err == nil {
		_ = probe.Close()
		t.Skip("user can still write to a read-only directory")
	}
	if openedRelease(path, "v1000") || openedRelease(path, "v1000") {
		t.Fatal("auto-opened a release without saving the marker")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if !openedRelease(path, "v1000") || openedRelease(path, "v1000") {
		t.Fatal("the first writable launch should show the notes once")
	}
}
