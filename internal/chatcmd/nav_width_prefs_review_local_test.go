package chatcmd

import (
	"path/filepath"
	"testing"
)

func TestDraggedSidebarWidthAndVisibilityPersistIndependently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairtask", "chat.json")
	if got := sidebarWidthWanted(path); got != 0 {
		t.Fatalf("no preference width = %d", got)
	}
	keepSidebar(path, false)
	keepSidebarWidth(path, 61)
	if got := sidebarWidthWanted(path); got != 61 {
		t.Fatalf("saved width = %d", got)
	}
	if sidebarWanted(path) {
		t.Fatal("width update changed visibility")
	}
	keepSidebar(path, true)
	if !sidebarWanted(path) {
		t.Fatal("visibility update not kept")
	}
	if got := sidebarWidthWanted(path); got != 61 {
		t.Fatalf("visibility update lost width: %d", got)
	}
}
