package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/desktop"
)

// A successful bootout can leave the old job visible even beyond the
// allowed teardown wait. Neither refresh nor uninstall may edit the plist
// or remove the installed marker until launchd actually removes the job.
func TestRelease4TeardownTimeoutDoesNotChangeInstalledJob(t *testing.T) {
	for _, command := range []string{"refresh", "uninstall"} {
		t.Run(command, func(t *testing.T) { requireTeardownTimeout(t, command) })
	}
}

func requireTeardownTimeout(t *testing.T, command string) {
	t.Helper()
	e, j := agentUpgradeFixture(t, "running", true)
	recordOwner(t, j.dir, j.pid, "v1302")
	before := release4Plist(t, e)
	stuck := &stuckRelease4Job{job: j}
	e.launchctl = stuck.run
	var out bytes.Buffer
	err := runAgent([]string{command}, e, &out)
	stuck.requireTimeout(t, err, out.String())
	if !bytes.Equal(before, release4Plist(t, e)) {
		t.Fatal("existing plist was changed")
	}
	requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: j.pid, Role: "agent", Version: "v1302"})
}

func release4Plist(t *testing.T, e agentEnv) []byte {
	t.Helper()
	b, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatalf("existing plist could not be read: %v", err)
	}
	return b
}

type stuckRelease4Job struct {
	job     *upgradeJob
	bootout bool
}

func (s *stuckRelease4Job) run(args ...string) ([]byte, error) {
	switch args[0] {
	case "bootout":
		s.bootout = true
		return nil, nil // old job never disappears
	case "bootstrap", "kickstart":
		s.job.t.Fatalf("attempted %s while old job remains loaded", args[0])
	}
	return s.job.launch(args...)
}

func (s *stuckRelease4Job) requireTimeout(t *testing.T, err error, out string) {
	t.Helper()
	if !s.bootout {
		t.Fatal("never requested bootout")
	}
	if err == nil {
		t.Fatalf("reported success while still loaded: %q", out)
	}
	if !teardownError(err.Error()) {
		t.Fatalf("must report teardown timeout: err=%v out=%q", err, out)
	}
}

func teardownError(message string) bool {
	message = strings.ToLower(message)
	for _, word := range []string{"stop", "loaded", "timeout"} {
		if strings.Contains(message, word) {
			return true
		}
	}
	return false
}
