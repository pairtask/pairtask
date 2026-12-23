package chat_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The host couldn't name the app's release and is itself behind (#743):
// the chat says to refresh the host tools, never to rerun the installer,
// which would roll an app that may be newer than what is published.
func TestChatUpdateNoticeForAnUnknownAppRefreshesTheHostOnly(t *testing.T) {
	notice := manualUpdateNotice("unknown", "update_host")
	delete(notice, "app_release")
	h := manualUpdateHarness(t, true, notice)
	frame := ansi.Strip(h.m.View().Content)
	v3Contains(t, frame, "refresh the host tools (pk version shows how)")
	chatEqual(t, "no installer rerun for an app that isn't known", strings.Contains(frame, "rerun the installer"), false)
	v2Command(h, "/version")
	v3Contains(t, ansi.Strip(h.m.View().Content), "refresh the host tools")
}
