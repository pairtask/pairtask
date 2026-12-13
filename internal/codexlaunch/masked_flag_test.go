package codexlaunch

import (
	"slices"
	"testing"
)

// #538: --mask-mcp names a configured server, never the launcher's own.
func TestMaskFlagRefusesTheRuntimeServer(t *testing.T) {
	var m maskedServers
	if err := m.Set("pairtask"); err != nil || len(m) != 1 {
		t.Fatalf("pairtask: %v %v", err, m)
	}
	for _, bad := range []string{"collab_runtime", "a.b", "", "x y"} {
		if err := m.Set(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

// #538: the App Server itself starts with the masked server off.
func TestAppServerStartsWithMaskedServersOff(t *testing.T) {
	got := codexLauncher{masked: []string{"pairtask"}}.appServerArgs()
	want := []string{"-c", "mcp_servers.pairtask.enabled=false", "app-server", "--listen", "stdio://"}
	if !slices.Equal(got, want) {
		t.Fatalf("app server args: %q", got)
	}
	if got := (codexLauncher{}).appServerArgs(); !slices.Equal(got, []string{"app-server", "--listen", "stdio://"}) {
		t.Fatalf("unmasked: %q", got)
	}
}
