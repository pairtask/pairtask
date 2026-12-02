// Package buildinfo is what a Pairtask binary says about itself, the same
// way everywhere (operator, 2026-12-01: "a meaningful and consistent
// version everywhere"): its release as people name it ("v1254"), the exact
// build behind it, the system it runs on, and the Desktop app it ships in.
package buildinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
)

// release is the release this binary was built for ("v1254", "v1254.1"),
// set by the release build:
//
//	-ldflags "-X github.com/pairtask/pairtask/internal/buildinfo.release=vN"
//
// "" for any other build.
var release string

// Version is the release as people name it ("v1254"), or "dev" for a
// build outside a release: a line people read never shows Go's build
// label. Build keeps the exact build for bug reports.
func Version() string {
	if release != "" {
		return release
	}
	return "dev"
}

// Build is the exact module version this binary was built from (Go's
// label, e.g. v0.0.0-20261201110811-3bf8f7923d23), or "dev": what a bug
// report needs beside the release.
func Build() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	switch info.Main.Version {
	case "", "(devel)":
		return "dev"
	}
	return info.Main.Version
}

// BuildBeside is Build when it says more than Version, else "": always the
// exact label of an unstamped build, beside its "dev".
func BuildBeside() string {
	if b := Build(); b != Version() {
		return b
	}
	return ""
}

var (
	osOnce sync.Once
	osName string
)

// OS is the system this binary runs on, as people name it: "macOS 15.6",
// "Linux 6.8"; the platform alone when its version can't be read.
func OS() string {
	osOnce.Do(func() { osName = systemName(runtime.GOOS) })
	return osName
}

func systemName(goos string) string {
	switch goos {
	case "darwin":
		return withVersion("macOS", macOSVersion())
	case "linux":
		return withVersion("Linux", linuxVersion())
	}
	return goos
}

func withVersion(name, version string) string {
	if version == "" {
		return name
	}
	return name + " " + version
}

func macOSVersion() string {
	out, err := exec.Command("sw_vers", "-productVersion").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// linuxVersion is the kernel's major.minor ("6.8").
func linuxVersion() string {
	data, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return majorMinor(strings.TrimSpace(string(data)))
}

var majorMinorRe = regexp.MustCompile(`^\d+\.\d+`)

func majorMinor(v string) string { return majorMinorRe.FindString(v) }

// appBundleID is the Pairtask Desktop app's bundle identifier.
const appBundleID = "ai.pairtask.app"

// AppVersion is the version of the Pairtask Desktop app whose bundle holds
// exe (Pairtask.app/Contents/MacOS/pairtask-desktop → Contents/Info.plist),
// "" when exe isn't in one, or the bundle is another app's: the agent ships
// inside the app, so this is the app it came with.
func AppVersion(exe string) string {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(exe)), "Info.plist"))
	if err != nil || plistString(data, "CFBundleIdentifier") != appBundleID {
		return ""
	}
	return plistString(data, "CFBundleShortVersionString")
}

// plistString is key's string value in an XML property list, or "".
func plistString(data []byte, key string) string {
	re := regexp.MustCompile(`<key>` + regexp.QuoteMeta(key) + `</key>\s*<string>([^<]{1,64})</string>`)
	if m := re.FindSubmatch(data); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}
