package buildinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhatsNewNamesOnlyTheStampedRelease(t *testing.T) {
	const body = "## What’s new in Pairtask v2021.2\n\n- One.\n- Two.\n- Three.\n"
	if got := changes("v2021.2", body); len(got) != 3 || got[0] != "One." {
		t.Fatalf("changes = %q", got)
	}
	for _, v := range []string{"dev", "v2021", "v2021.3", "v2022", ""} {
		if got := changes(v, body); len(got) != 0 {
			t.Fatalf("%s borrowed %q", v, got)
		}
	}
	if got := changes("v2021.2", ""); len(got) != 0 {
		t.Fatalf("missing summary = %q", got)
	}
}

func TestTheReleaseNamesTheVersionAndTheBuildStaysBeside(t *testing.T) {
	was := release
	t.Cleanup(func() { release = was })
	release = ""
	if Version() != "dev" {
		t.Fatalf("outside a release: version %q, want dev", Version())
	}
	if b := Build(); b != "dev" && BuildBeside() != b {
		t.Fatalf("outside a release the exact build stays beside: %q", BuildBeside())
	}
	release = "v1254"
	if Version() != "v1254" {
		t.Fatalf("version %q", Version())
	}
	if BuildBeside() != Build() {
		t.Fatalf("beside %q, build %q", BuildBeside(), Build())
	}
}

func TestTheAppVersionComesFromTheBundleTheAgentShipsIn(t *testing.T) {
	contents := filepath.Join(t.TempDir(), "Pairtask.app", "Contents")
	exe := filepath.Join(contents, "MacOS", "pairtask-desktop")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0"?><plist version="1.0"><dict>
	<key>CFBundleIdentifier</key><string>ai.pairtask.app</string>
	<key>CFBundleName</key><string>Pairtask</string>
	<key>CFBundleShortVersionString</key>
	<string>1.1254.0</string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := AppVersion(exe); got != "1.1254.0" {
		t.Fatalf("app version %q", got)
	}
	if got := AppVersion(filepath.Join(t.TempDir(), "bin", "pairtask-desktop")); got != "" {
		t.Fatalf("outside a bundle: %q", got)
	}
	other := filepath.Join(t.TempDir(), "Other.app", "Contents")
	if err := os.MkdirAll(filepath.Join(other, "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := `<plist><dict><key>CFBundleIdentifier</key><string>com.example.other</string><key>CFBundleShortVersionString</key><string>9.9</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(other, "Info.plist"), []byte(foreign), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := AppVersion(filepath.Join(other, "MacOS", "pairtask-desktop")); got != "" {
		t.Fatalf("another app's bundle: %q", got)
	}
}

func TestTheSystemIsNamedAsPeopleNameIt(t *testing.T) {
	if got := majorMinor("6.8.0-117-generic"); got != "6.8" {
		t.Fatalf("kernel %q", got)
	}
	if withVersion("macOS", "15.6") != "macOS 15.6" || withVersion("Linux", "") != "Linux" {
		t.Fatal("system names")
	}
}
