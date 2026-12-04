package desktop

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The broker's log goes to its file as well as where it went before, and
// the file rotates by size, keeping three older files.
func TestBrokerLogTeesAndRotates(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	log, f := brokerLog(slog.New(slog.NewTextHandler(&stderr, nil)), dir)
	if f == nil {
		t.Fatal("no log file")
	}
	defer f.Close()
	log.With("part", "hub").Info("first line", "n", 1)
	path := filepath.Join(dir, "logs", brokerLogName)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{string(got), stderr.String()} {
		if !strings.Contains(out, "first line") || !strings.Contains(out, "part=hub") {
			t.Fatalf("missing the record or its attributes: %q", out)
		}
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("log file mode %v, want 0600", info.Mode().Perm())
	}
	line := strings.Repeat("x", 1<<20) + "\n"
	for range 5*brokerLogKeep + 2 { // well past three rotations
		if _, err := f.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= brokerLogKeep; i++ {
		info, err := os.Stat(path + "." + string(rune('0'+i)))
		if err != nil {
			t.Fatalf("older file %d: %v", i, err)
		}
		if info.Size() > brokerLogMax {
			t.Fatalf("older file %d is %d bytes, over the cap", i, info.Size())
		}
	}
	if _, err := os.Stat(path + "." + string(rune('0'+brokerLogKeep+1))); !os.IsNotExist(err) {
		t.Fatal("more older files kept than brokerLogKeep")
	}
}

// A data directory whose logs can't be written still runs: stderr alone.
func TestBrokerLogFallsBackToStderr(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "logs"), nil, 0o600); err != nil { // a file where the folder goes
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
		t.Fatal(err)
	}
}
