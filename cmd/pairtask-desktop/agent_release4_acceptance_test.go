package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/desktop"
)

// The release 4 cases (codex-1's acceptance tests, the same assertions as
// written, with their setup and checks as helpers).

const (
	disabledList = "disabled services = {\n\t\"ai.pairtask.desktop\" => disabled\n}\n"
	enabledList  = "disabled services = {\n\t\"ai.pairtask.desktop\" => enabled\n}\n"
	bootstrapIO  = "Bootstrap failed: 5: Input/output error"
)

// clientHeldJob is an installed, unloaded login item whose node a client
// of this version holds, and the plist as it was before refresh.
func clientHeldJob(t *testing.T) (agentEnv, *upgradeJob, []byte) {
	t.Helper()
	e, j := agentUpgradeFixture(t, "unloaded", false)
	recordOwner(t, j.dir, 99, e.version)
	if err := rewriteUpgradeOwnerRole(j.dir, "client"); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatal(err)
	}
	return e, j, previous
}

// failingBootstrap answers print-disabled with list and refuses every
// bootstrap; enable is never allowed from a refresh.
func failingBootstrap(t *testing.T, j *upgradeJob, list string) func(...string) ([]byte, error) {
	return func(args ...string) ([]byte, error) {
		switch args[0] {
		case "print-disabled":
			return []byte(list), nil
		case "bootstrap":
			return []byte(bootstrapIO), errors.New("exit status 5")
		case "enable":
			t.Fatal("automatic refresh must not silently override an explicit macOS disabled state")
		}
		return j.launch(args...)
	}
}

func runRefresh(e agentEnv) (string, error) {
	var out bytes.Buffer
	err := runAgent([]string{"refresh"}, e, &out)
	return out.String(), err
}

// requireClientKept: the plist is as it was, and the client still owns the
// node.
func requireClientKept(t *testing.T, e agentEnv, j *upgradeJob, previous []byte) {
	t.Helper()
	got, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatalf("existing plist unreadable: %v", err)
	}
	if !bytes.Equal(got, previous) {
		t.Fatal("existing plist was changed")
	}
	requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: 99, Role: "client", Version: e.version})
}

// Release 4: an installed plist can exist even when launchd does not load
// the job. A bootstrap error alone (5: I/O) does not identify a disabled job.
func TestRelease4DisabledLoginJobHasActionableOutcome(t *testing.T) {
	e, j, previous := clientHeldJob(t)
	e.launchctl = failingBootstrap(t, j, disabledList)
	out, err := runRefresh(e)
	if err == nil {
		t.Fatalf("a disabled login job refreshed without an error: %q", out)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "disabled") {
		t.Fatalf("an installed but disabled login job needs a specific diagnostic: error=%v, output=%q", err, out)
	}
	requireClientKept(t, e, j, previous)
}

func TestRelease4BootstrapFailurePreservesExistingNode(t *testing.T) {
	e, j, previous := clientHeldJob(t)
	e.launchctl = failingBootstrap(t, j, enabledList)
	out, err := runRefresh(e)
	if err == nil || !strings.Contains(err.Error(), "Input/output error") {
		t.Fatalf("bootstrap failure lost: err=%v, output=%q", err, out)
	}
	if strings.Contains(out, "runs this version now") {
		t.Fatalf("bootstrap failure reported success: %q", out)
	}
	requireClientKept(t, e, j, previous)
}

// slowLaunchd is launchd letting go late: a bootout that succeeds while
// the job stays visible for two prints, and a first bootstrap after the
// job is gone that still fails.
type slowLaunchd struct {
	j                 *upgradeJob
	stopping          bool
	failedAfterUnload bool
	printsAfterStop   int
	bootstrapAttempts int
}

func (s *slowLaunchd) run(args ...string) ([]byte, error) {
	switch args[0] {
	case "print-disabled":
		return []byte(enabledList), nil
	case "bootout":
		// A successful command is not proof launchd removed the job.
		s.stopping = true
		return nil, nil
	case "print":
		s.countPrint()
	case "bootstrap":
		if s.refuseBootstrap() {
			return []byte(bootstrapIO), errors.New("exit status 5")
		}
	}
	return s.j.launch(args...)
}

// countPrint: two prints after the bootout, then the job is gone.
func (s *slowLaunchd) countPrint() {
	if !s.stopping {
		return
	}
	if s.j.state == "unloaded" {
		return
	}
	if s.j.pid == 242 { // the new agent: counting is over
		return
	}
	s.printsAfterStop++
	if s.printsAfterStop >= 2 {
		s.j.state = "unloaded"
	}
}

// refuseBootstrap refuses while the job is still there, and once more
// right after it's gone.
func (s *slowLaunchd) refuseBootstrap() bool {
	s.bootstrapAttempts++
	if s.j.state != "unloaded" {
		return true
	}
	if !s.failedAfterUnload {
		s.failedAfterUnload = true
		return true
	}
	return false
}

// launchd bootout can return while its old job is still visible, and even
// after the old job disappears the first bootstrap may fail transiently.
// Refresh should recover rather than restore the same unloaded service.
func TestRelease4WaitsForAsyncBootoutAndRetriesBootstrap(t *testing.T) {
	e, j := agentUpgradeFixture(t, "running", false)
	recordOwner(t, j.dir, j.pid, "v1302")
	j.onStart = j.newOwner
	s := &slowLaunchd{j: j}
	e.launchctl = s.run
	out, err := runRefresh(e)
	if err != nil || !strings.Contains(out, "runs this version now") {
		t.Fatalf("transient launchd race was not recovered: err=%v, output=%q, post-bootout prints=%d, bootstrap attempts=%d", err, out, s.printsAfterStop, s.bootstrapAttempts)
	}
	if s.printsAfterStop < 2 || s.bootstrapAttempts < 2 {
		t.Fatalf("did not verify unload and retry: prints=%d, bootstrap attempts=%d", s.printsAfterStop, s.bootstrapAttempts)
	}
	if !s.failedAfterUnload {
		t.Fatal("the first bootstrap after the unload never failed, so the retry wasn't exercised")
	}
	requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: 242, Role: "agent", Version: e.version})
}
