package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/desktop"
)

// Release 4: an installed plist can exist even when launchd does not load
// the job. A bootstrap error alone (5: I/O) does not identify a disabled job.
func TestRelease4DisabledLoginJobHasActionableOutcome(t *testing.T) {
	e, j := agentUpgradeFixture(t, "unloaded", false)
	recordOwner(t, j.dir, 99, e.version)
	if err := rewriteUpgradeOwnerRole(j.dir, "client"); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatal(err)
	}
	e.launchctl = func(args ...string) ([]byte, error) {
		switch args[0] {
		case "print-disabled":
			return []byte("disabled services = {\n\t\"ai.pairtask.desktop\" => disabled\n}\n"), nil
		case "bootstrap":
			return []byte("Bootstrap failed: 5: Input/output error"), errors.New("exit status 5")
		case "enable":
			t.Fatal("automatic refresh must not silently override an explicit macOS disabled state")
		}
		return j.launch(args...)
	}
	var out bytes.Buffer
	err = runAgent([]string{"refresh"}, e, &out)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "disabled") {
		t.Fatalf("an installed but disabled login job needs a specific diagnostic: error=%v, output=%q", err, out.String())
	}
	if got, readErr := os.ReadFile(e.plistPath()); readErr != nil || !bytes.Equal(got, previous) {
		t.Fatalf("disabled job's existing plist was changed: %v", readErr)
	}
	requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: 99, Role: "client", Version: e.version})
}

func TestRelease4BootstrapFailurePreservesExistingNode(t *testing.T) {
	e, j := agentUpgradeFixture(t, "unloaded", false)
	recordOwner(t, j.dir, 99, e.version)
	if err := rewriteUpgradeOwnerRole(j.dir, "client"); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatal(err)
	}
	e.launchctl = func(args ...string) ([]byte, error) {
		switch args[0] {
		case "print-disabled":
			return []byte("disabled services = {\n\t\"ai.pairtask.desktop\" => enabled\n}\n"), nil
		case "bootstrap":
			return []byte("Bootstrap failed: 5: Input/output error"), errors.New("exit status 5")
		}
		return j.launch(args...)
	}
	var out bytes.Buffer
	err = runAgent([]string{"refresh"}, e, &out)
	if err == nil || !strings.Contains(err.Error(), "Input/output error") || strings.Contains(out.String(), "runs this version now") {
		t.Fatalf("bootstrap failure lost or falsely reported success: err=%v, output=%q", err, out.String())
	}
	if got, readErr := os.ReadFile(e.plistPath()); readErr != nil || !bytes.Equal(got, previous) {
		t.Fatalf("failed bootstrap changed existing plist: %v", readErr)
	}
	requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: 99, Role: "client", Version: e.version})
}

// launchd bootout can return while its old job is still visible, and even
// after the old job disappears the first bootstrap may fail transiently.
// Refresh should recover rather than restore the same unloaded service.
func TestRelease4WaitsForAsyncBootoutAndRetriesBootstrap(t *testing.T) {
	e, j := agentUpgradeFixture(t, "running", false)
	recordOwner(t, j.dir, j.pid, "v1302")
	j.onStart = j.newOwner
	stopping, failedAfterUnload := false, false
	printsAfterStop, bootstrapAttempts := 0, 0
	e.launchctl = func(args ...string) ([]byte, error) {
		switch args[0] {
		case "print-disabled":
			return []byte("disabled services = {\n\t\"ai.pairtask.desktop\" => enabled\n}\n"), nil
		case "bootout":
			// A successful command is not proof launchd removed the job.
			stopping = true
			return nil, nil
		case "print":
			if stopping && j.state != "unloaded" && j.pid != 242 {
				printsAfterStop++
				if printsAfterStop >= 2 {
					j.state = "unloaded"
				}
			}
		case "bootstrap":
			bootstrapAttempts++
			if j.state != "unloaded" || !failedAfterUnload {
				if j.state == "unloaded" {
					failedAfterUnload = true
				}
				return []byte("Bootstrap failed: 5: Input/output error"), errors.New("exit status 5")
			}
		}
		return j.launch(args...)
	}
	var out bytes.Buffer
	err := runAgent([]string{"refresh"}, e, &out)
	if err != nil || !strings.Contains(out.String(), "runs this version now") {
		t.Fatalf("transient launchd race was not recovered: err=%v, output=%q, post-bootout prints=%d, bootstrap attempts=%d", err, out.String(), printsAfterStop, bootstrapAttempts)
	}
	if printsAfterStop < 2 || bootstrapAttempts < 2 || !failedAfterUnload {
		t.Fatalf("did not verify unload and retry transient bootstrap: prints=%d, bootstrap attempts=%d", printsAfterStop, bootstrapAttempts)
	}
	requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: 242, Role: "agent", Version: e.version})
}
