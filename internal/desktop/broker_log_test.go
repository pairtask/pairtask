package desktop

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openTestLog(t *testing.T, dir string) (*slog.Logger, *rotatingFile, *bytes.Buffer) {
	t.Helper()
	var stderr bytes.Buffer
	log, f := brokerLog(slog.New(slog.NewTextHandler(&stderr, nil)), dir)
	if f == nil {
		t.Fatalf("no log file: %s", stderr.String())
	}
	t.Cleanup(func() { f.Close() })
	return log, f, &stderr
}

func logPath(dir string) string { return filepath.Join(dir, "logs", brokerLogName) }

func readLog(t *testing.T, dir string) string {
	t.Helper()
	got, err := os.ReadFile(logPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func requireMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != want {
		t.Fatalf("%s mode %v, want %v", path, info.Mode().Perm(), want)
	}
}

// fill writes n lines of a mebibyte each.
func fill(t *testing.T, f *rotatingFile, n int) {
	t.Helper()
	line := []byte(strings.Repeat("x", 1<<20-1) + "\n")
	for range n {
		if _, err := f.Write(line); err != nil {
			t.Fatal(err)
		}
	}
}

// The broker's log goes to its file as well as where it went before.
func TestBrokerLogTees(t *testing.T) {
	dir := t.TempDir()
	log, _, stderr := openTestLog(t, dir)
	log.With("part", "hub").Info("first line", "n", 1)
	for _, out := range []string{readLog(t, dir), stderr.String()} {
		if !strings.Contains(out, "first line") || !strings.Contains(out, "part=hub") {
			t.Fatalf("missing the record or its attributes: %q", out)
		}
	}
	requireMode(t, logPath(dir), 0o600)
}

// The file rotates by size and keeps brokerLogKeep older files, each
// within the cap.
func TestBrokerLogRotates(t *testing.T) {
	dir := t.TempDir()
	_, f, _ := openTestLog(t, dir)
	fill(t, f, 5*brokerLogKeep+7)
	for i := 1; i <= brokerLogKeep; i++ {
		info, err := os.Stat(f.numbered(i))
		if err != nil {
			t.Fatalf("older file %d: %v", i, err)
		}
		if info.Size() > brokerLogMax {
			t.Fatalf("older file %d is %d bytes, over the cap", i, info.Size())
		}
	}
	if _, err := os.Stat(f.numbered(brokerLogKeep + 1)); !os.IsNotExist(err) {
		t.Fatal("more older files kept than brokerLogKeep")
	}
}

// When the live file can't be moved aside, nothing is appended past the
// cap; once it can, the log rotates and goes on (codex-1).
func TestBrokerLogNeverGrowsPastCapWhenRotationFails(t *testing.T) {
	dir := t.TempDir()
	_, f, _ := openTestLog(t, dir)
	fill(t, f, 5)
	logs := filepath.Dir(logPath(dir))
	if err := os.Chmod(logs, 0o500); err != nil { // no rename in the folder
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(logs, 0o700) })
	if _, err := f.Write([]byte("past the cap\n")); err == nil {
		t.Skip("this system renames in a read-only folder (running as root?)")
	}
	if strings.Contains(readLog(t, dir), "past the cap") {
		t.Fatal("appended past the cap after a failed rotation")
	}
	if err := os.Chmod(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("after\n")); err != nil {
		t.Fatalf("no recovery once rotation works: %v", err)
	}
	if got := readLog(t, dir); got != "after\n" {
		t.Fatalf("new live file = %q", got)
	}
}

// An older log with a wider mode is made private when the broker opens it.
func TestBrokerLogMakesAnOlderFilePrivate(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(logPath(dir)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath(dir), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(logPath(dir), 0o644); err != nil {
		t.Fatal(err)
	}
	openTestLog(t, dir)
	requireMode(t, logPath(dir), 0o600)
}

// A data directory whose log can't be written still runs: stderr alone.
func TestBrokerLogFallsBackToStderr(t *testing.T) {
	for name, block := range map[string]func(dir string) error{
		"logs is a file":    func(dir string) error { return os.WriteFile(filepath.Join(dir, "logs"), nil, 0o600) },
		"log is not a file": func(dir string) error { return os.MkdirAll(logPath(dir), 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := block(dir); err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			log, f := brokerLog(slog.New(slog.NewTextHandler(&stderr, nil)), dir)
			if f != nil {
				t.Fatal("a log file where none can be")
			}
			log.Info("still logs")
			if !strings.Contains(stderr.String(), "still logs") || !strings.Contains(stderr.String(), "stderr only") {
				t.Fatalf("stderr: %q", stderr.String())
			}
			if err := f.Close(); err != nil {
				t.Fatal(fmt.Errorf("closing no file: %w", err))
			}
		})
	}
}
