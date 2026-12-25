package chat

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The host's update notice (#78): which app release the containers run,
// which is published, and the manual step the host suggests. The chat only
// shows it. Every word comes from a validated enum or tag and fixed text
// here; nothing in the notice runs, and the update itself happens on the
// host. A custom deployment's flags never reach the broker, so its step is
// read on the host with `pk version`.

const buildTagPrefix = "workspace-v0.0.0-build."

// Match the host's ADVICE_TTL even when a fresh notice ages in an open chat.
const updateAdviceTTL = 5 * time.Minute

// setUpdateNotice installs a snapshot's notice: none from an older broker,
// or before the host reported one.
func (m *Model) setUpdateNotice(snap *protocol.OperatorSnapshot) {
	m.update = nil
	if n := snap.UpdateNotice; n != nil && n.Validate(time.Now()) == nil {
		notice := *n
		m.update = &notice
	}
}

// updateNoticeChanged reads the snapshot again for the new notice.
func (m *Model) updateNoticeChanged() tea.Cmd { return m.refreshStatuses() }

// updateReminder is the footer's lowest-priority reminder: shown only when
// the host found a step to take.
func (m *Model) updateReminder() string {
	n := m.update
	if n == nil || n.Action == protocol.UpdateActionNone {
		return ""
	}
	now := time.Now()
	if refreshDue(n, now) {
		return bandWarn.Render("update") + bandStyle.Render(" · "+refreshStep(n)+" · "+checkedText(n, now))
	}
	head := "update: " + buildName(n.AvailableRelease) + " available"
	switch {
	case n.State == protocol.UpdateMixed:
		head += " (containers differ)"
	case n.AppRelease != "":
		head += " (running " + shortName(buildName(n.AppRelease)) + ")"
	}
	return bandWarn.Render(head) + bandStyle.Render(" · "+hostStep(n))
}

func refreshDue(n *protocol.UpdateNotice, now time.Time) bool {
	if n.AvailableState == protocol.AvailableStale {
		return true
	}
	// A known app upgrade remains actionable as a successful check ages.
	if n.Action == protocol.UpdateActionUpgradeApp {
		return false
	}
	at, err := time.Parse(time.RFC3339, n.CheckedAt)
	return err == nil && now.Sub(at) >= updateAdviceTTL
}

func refreshStep(n *protocol.UpdateNotice) string {
	step := "host: pk version --refresh"
	if n.Scope == protocol.ScopeCustom {
		step += " with the same --project/--remote/--repo"
	}
	return step
}

// hostStep is the fixed words for the notice's action.
func hostStep(n *protocol.UpdateNotice) string {
	switch {
	case n.Scope == protocol.ScopeCustom:
		return "on the host: pk version with the same --project/--remote/--repo shows the command"
	case n.Action == protocol.UpdateActionUpgradeApp:
		return "host: pk upgrade"
	case n.Action == protocol.UpdateActionUpdateHost && n.State == protocol.UpdateUnknown:
		// The app couldn't be named, so only the host's tools are
		// refreshed: the installer without provisioning (#743).
		return "host: refresh the host tools (pk version shows how)"
	case n.Action == protocol.UpdateActionUpdateHost:
		return "host: rerun the installer (pk version shows it)"
	}
	return ""
}

func (m *Model) versionCommand(argument) tea.Cmd {
	m.status = m.versionLine(time.Now())
	m.showRelease()
	return nil
}

// versionLine is /version: what the host last reported, how old the check
// of the latest release is, and the step, all from the notice.
func (m *Model) versionLine(now time.Time) string {
	if !m.session.HasCapability(protocol.CapabilityUpdateNotice) {
		return "version: this broker does not report versions"
	}
	n := m.update
	if n == nil {
		return "version: not reported yet (run pk version on the host)"
	}
	parts := []string{"app " + appVersion(n), "host " + orUnknown(buildName(n.HostRelease))}
	latest := "latest " + orUnknown(buildName(n.AvailableRelease))
	checked := checkedText(n, now)
	if refreshDue(n, now) {
		// Put the age and command first so both fit in an 80-column terminal.
		return "version: " + checked + " · " + refreshStep(n) + " · " + strings.Join(append(parts, latest), " · ")
	}
	latest += " (" + checked + ")"
	if n.Action != protocol.UpdateActionNone {
		// The draft or a panel can hide the footer. Keep the step in view here.
		return "version: " + latest + " · " + hostStep(n) + " · " + strings.Join(parts, " · ")
	}
	advice := "no step suggested; pk version on the host has details"
	if n.State == protocol.UpdateCurrent {
		advice = "up to date"
	}
	return "version: " + strings.Join(append(parts, latest, advice), " · ")
}

func appVersion(n *protocol.UpdateNotice) string {
	switch {
	case n.State == protocol.UpdateMixed:
		return "mixed (containers differ)"
	case n.AppRelease != "":
		return buildName(n.AppRelease)
	case n.AppCommit != "":
		return "unknown (commit " + n.AppCommit[:12] + ")"
	}
	return "unknown"
}

// checkedText is the age of the latest-release check, and whether the host
// called its knowledge stale or failed.
func checkedText(n *protocol.UpdateNotice, now time.Time) string {
	text := "never checked"
	if at, err := time.Parse(time.RFC3339, n.CheckedAt); err == nil {
		text = "checked " + ago(now.Sub(at)) + " ago"
	}
	switch n.AvailableState {
	case protocol.AvailableStale:
		text += ", stale"
	case protocol.AvailableCheckFailed:
		text += ", check failed"
	}
	return text
}

func ago(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return "<1m"
}

// buildName shortens a release tag to "build N.M"; other text is never shown.
// buildName is how a release reads: "build N.A" for a legacy tag, and
// "Pairtask N" (or N.P for a hotfix) for a browser-style vN tag.
func buildName(tag string) string {
	if strings.HasPrefix(tag, buildTagPrefix) {
		return "build " + strings.TrimPrefix(tag, buildTagPrefix)
	}
	if numberedTag.MatchString(tag) {
		return "Pairtask " + strings.TrimPrefix(tag, "v")
	}
	return ""
}

// numberedTag is a browser-style release tag: vN, or vN.P for a hotfix.
var numberedTag = regexp.MustCompile(`^v[1-9][0-9]{0,8}(\.[1-9][0-9]{0,3})?$`)

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// shortName is a release name without its leading word, for "running …".
func shortName(name string) string {
	return strings.TrimPrefix(strings.TrimPrefix(name, "build "), "Pairtask ")
}
