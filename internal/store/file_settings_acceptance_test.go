package store_test

import (
	"path/filepath"
	"testing"

	"github.com/pairtask/pairtask/internal/store"
)

func TestFileSettingsAcceptanceIndependentAndDurable(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "settings.db")
	db := pairSQLite(t, path)
	p := db.PeerMessages()
	defaults := store.FileSettings{Receive: "ask", Send: "ask", AgentAccess: "release"}
	got, err := p.FileSettings(ctx)
	pairOK(t, err)
	pairEqual(t, got, defaults)
	changed := store.FileSettings{Receive: "auto", Send: "others", AgentAccess: "verify"}
	pairOK(t, p.SetFileSettings(ctx, changed))
	for _, bad := range []store.FileSettings{
		{Receive: "never", Send: "ask", AgentAccess: "verify"},
		{Receive: "auto", Send: "full", AgentAccess: "release"},
		{Receive: "full", Send: "never", AgentAccess: "ask"},
	} {
		if err := p.SetFileSettings(ctx, bad); err == nil {
			t.Fatalf("accepted invalid settings %+v", bad)
		}
	}
	pairOK(t, db.Close())
	got, err = pairSQLite(t, path).PeerMessages().FileSettings(ctx)
	pairOK(t, err)
	pairEqual(t, got, changed)
}

func TestFileSettingsChangeOnlyWhatIsNamed(t *testing.T) {
	ctx := t.Context()
	p := pairSQLite(t, filepath.Join(t.TempDir(), "settings.db")).PeerMessages()
	for _, step := range []struct{ change, want store.FileSettings }{
		{store.FileSettings{Send: "never"}, store.FileSettings{Receive: "ask", Send: "never", AgentAccess: "release"}},
		{store.FileSettings{AgentAccess: "verify"}, store.FileSettings{Receive: "ask", Send: "never", AgentAccess: "verify"}},
		{store.FileSettings{Send: "ask"}, store.FileSettings{Receive: "ask", Send: "ask", AgentAccess: "verify"}},
		{store.FileSettings{Receive: "auto"}, store.FileSettings{Receive: "auto", Send: "ask", AgentAccess: "verify"}},
	} {
		pairOK(t, p.SetFileSettings(ctx, step.change))
		got, err := p.FileSettings(ctx)
		pairOK(t, err)
		pairEqual(t, got, step.want)
	}
	if err := p.SetFileSettings(ctx, store.FileSettings{Receive: "never"}); err == nil {
		t.Fatal("accepted a mode the setting doesn't have")
	}
}

func TestFileSettingsAcceptanceExecutableDetection(t *testing.T) {
	for _, tc := range []struct {
		label, body string
		exec        bool
	}{
		{"log.txt", "#!", true}, {"log.txt", "MZ", true}, {"log.txt", "\x7fELF", true}, {"log.txt", "\xca\xfe\xba\xbe", true},
		{"report.PKG", "", true}, {"test.app/Contents/foo", "", true}, {"start.command", "", true}, {"safe.sh.txt", "text", false}, {"notes.txt", "", false},
	} {
		if store.IsExecutable([]byte(tc.body), tc.label) != tc.exec {
			t.Errorf("wrong classification for %q with prefix %q", tc.label, tc.body)
		}
	}
}
