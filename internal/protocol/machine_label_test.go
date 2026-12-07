package protocol

import (
	"strings"
	"testing"
)

// #557: one label for a machine everywhere: its name and four hex of its
// key, or "Unnamed" with them; never a guessed device type.
func TestMachineLabel(t *testing.T) {
	key := "sha256:e926af21" + strings.Repeat("0", 56)
	for _, tc := range []struct{ name, key, want string }{
		{"siamion-home-sandbox", key, "siamion-home-sandbox · e926"},
		{"", key, "Unnamed · e926"},
		{"siamion-home-sandbox", "", "siamion-home-sandbox"},
		{"", "", "Unnamed"},
	} {
		if got := MachineLabel(tc.name, tc.key); got != tc.want {
			t.Errorf("MachineLabel(%q, %q) = %q, want %q", tc.name, tc.key, got, tc.want)
		}
	}
}
