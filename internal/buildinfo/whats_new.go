package buildinfo

import (
	"embed"
	"regexp"
	"strconv"
	"strings"
)

// The directory has a README in every build. The release builder adds
// current.md to the source archive only for a new, checked summary.
//
//go:embed whatsnew
var summaries embed.FS

var numberedRelease = regexp.MustCompile(`^v([1-9][0-9]{0,8})(?:\.([1-9][0-9]{0,3}))?$`)

// ReleaseNumber orders a sandbox release and its hotfixes, or zero when
// there is no release (including a dev build).
func ReleaseNumber(version string) int64 {
	parts := numberedRelease.FindStringSubmatch(version)
	if parts == nil {
		return 0
	}
	main, _ := strconv.ParseInt(parts[1], 10, 64)
	patch, _ := strconv.ParseInt(parts[2], 10, 64)
	return main*10000 + patch
}

// WhatsNew returns the user-facing lines for this binary's own release.
func WhatsNew() []string {
	body, _ := summaries.ReadFile("whatsnew/current.md")
	return changes(Version(), string(body))
}

func changes(version, body string) []string {
	heading, text, ok := strings.Cut(body, "\n\n")
	if !ok || ReleaseNumber(version) == 0 {
		return nil
	}
	if heading != "## What’s new in Pairtask "+version {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) < 3 || len(lines) > 6 {
		return nil
	}
	for i, line := range lines {
		if !strings.HasPrefix(line, "- ") {
			return nil
		}
		lines[i] = strings.TrimPrefix(line, "- ")
	}
	return lines
}
