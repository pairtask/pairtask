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
		t.Run(command, func(t *testing.T) {
			e, j := agentUpgradeFixture(t, "running", true)
			recordOwner(t, j.dir, j.pid, "v1302")
			before, err := os.ReadFile(e.plistPath())
			if err != nil {
				t.Fatal(err)
			}
			bootout := false
			e.launchctl = func(args ...string) ([]byte, error) {
				switch args[0] {
				case "bootout":
					bootout = true
					return nil, nil // the old job never disappears
				case "bootstrap", "kickstart":
					t.Fatalf("attempted %s while old job remains loaded", args[0])
				}
				return j.launch(args...)
			}
			var out bytes.Buffer
			err = runAgent([]string{command}, e, &out)
			if !bootout || err == nil || !(strings.Contains(strings.ToLower(err.Error()), "stop") || strings.Contains(strings.ToLower(err.Error()), "loaded") || strings.Contains(strings.ToLower(err.Error()), "timeout")) {
				t.Fatalf("must report teardown timeout: bootout=%v err=%v out=%q", bootout, err, out.String())
			}
			after, err := os.ReadFile(e.plistPath())
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("existing plist changed or removed: %v", err)
			}
			requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: j.pid, Role: "agent", Version: "v1302"})
		})
	}
}
