package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/desktop"
)

type upgradeJobState string
type upgradeLaunchVerb string
type upgradeOwnerRole string

// upgradeJob is launchd's observable state, not a real service. A bootstrap
// can succeed without starting a new owner (for example, while an extension
// holds the data directory). Tests never touch the host's actual launchd job.
type upgradeJob struct {
	t       *testing.T
	dir     string
	state   upgradeJobState
	pid     int
	onStart func()
	calls   []string
}

func (j *upgradeJob) launch(args ...string) ([]byte, error) {
	j.calls = append(j.calls, strings.Join(args, " "))
	switch args[0] {
	case "print":
		if j.state == "unloaded" {
			return []byte("Could not find service"), errors.New("not loaded")
		}
		return []byte(fmt.Sprintf("gui/501/ai.pairtask.desktop = {\n\tstate = %s\n\tpid = %d\n}\n", j.state, j.pid)), nil
	case "print-disabled":
		return []byte("disabled services = {\n}\n"), nil // nothing disabled
	case "bootout":
		j.state = "unloaded"
	case "bootstrap", "kickstart":
		j.state, j.pid = "running", 242
		if j.onStart != nil {
			j.onStart()
		}
	default:
		j.t.Fatalf("unexpected launchctl command: %v", args)
	}
	return nil, nil
}

func (j *upgradeJob) called(verb upgradeLaunchVerb) bool {
	for _, call := range j.calls {
		if strings.HasPrefix(call, string(verb)+" ") {
			return true
		}
	}
	return false
}

func agentUpgradeFixture(t *testing.T, state upgradeJobState, oldPath bool) (agentEnv, *upgradeJob) {
	t.Helper()
	j := &upgradeJob{t: t, dir: t.TempDir(), state: state, pid: 142}
	e := agentEnv{goos: "darwin", uid: 501, home: t.TempDir(), exe: "/Applications/Pairtask.app/Contents/MacOS/pairtask-desktop", version: "v1332", launchctl: j.launch, settle: 250 * time.Millisecond}
	installed := e
	if oldPath {
		installed.exe = "/Users/test/Downloads/Pairtask.app/Contents/MacOS/pairtask-desktop"
	}
	if err := installed.writePlist(j.dir); err != nil {
		t.Fatal(err)
	}
	return e, j
}

func (j *upgradeJob) newOwner() {
	recordOwner(j.t, j.dir, 242, "v1332")
}

func TestAgentUpgradeRestoresAnInstalledButUnloadedJob(t *testing.T) {
	e, j := agentUpgradeFixture(t, "unloaded", false)
	recordOwner(t, j.dir, 99, "v1302")
	if err := rewriteUpgradeOwnerRole(j.dir, "client"); err != nil {
		t.Fatal(err)
	}
	j.onStart = j.newOwner
	out := refresh(t, e)
	if !j.called("bootstrap") {
		t.Fatalf("installed, unloaded agent was left unloaded: %q; calls %v", out, j.calls)
	}
	plist := plistText(t, e)
	if !strings.Contains(plist, e.exe) || installedDir([]byte(plist)) != j.dir {
		t.Fatalf("replacement did not preserve data folder and use the new app: %s", plist)
	}
}

func TestAgentUpgradeReplacesStoppedJobWithOldExecutable(t *testing.T) {
	e, j := agentUpgradeFixture(t, "not running", true)
	j.onStart = j.newOwner
	out := refresh(t, e)
	if !j.called("bootstrap") || j.called("kickstart") {
		t.Fatalf("old-path stopped job must be reinstalled, not kicked in place: %q; calls %v", out, j.calls)
	}
	if !strings.Contains(plistText(t, e), e.exe) {
		t.Fatal("launchd still points to the old app")
	}
}

func TestAgentUpgradeRejectsBootstrapWithoutNewOwner(t *testing.T) {
	e, j := agentUpgradeFixture(t, "running", false)
	recordOwner(t, j.dir, 142, "v1302")
	// launchctl says bootstrap succeeded and a process started, but the
	// record still belongs to the previous build.
	var out bytes.Buffer
	err := runAgent([]string{"refresh"}, e, &out)
	if err == nil || strings.Contains(out.String(), "it runs this version now") {
		t.Fatalf("reported successful upgrade without current owner: err=%v out=%q calls=%v", err, out.String(), j.calls)
	}
	if !j.called("bootstrap") {
		t.Fatalf("did not try replacing stale agent: %v", j.calls)
	}
}

func TestAgentUpgradeDoesNotConfuseClientOwnerWithNewAgent(t *testing.T) {
	e, j := agentUpgradeFixture(t, "running", false)
	recordOwner(t, j.dir, 99, "v1302")
	// The recorded pid is not the launchd job. A live client/extension
	// can keep owning the database while the new daemon waits.
	err := rewriteUpgradeOwnerRole(j.dir, "client")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = runAgent([]string{"refresh"}, e, &out)
	if err == nil || strings.Contains(out.String(), "it runs this version now") {
		t.Fatalf("client still owns old broker, but refresh reported success: err=%v out=%q", err, out.String())
	}
	requireUpgradeOwner(t, j, desktop.OwnerInfo{PID: 99, Role: "client", Version: "v1302"})
}

func requireUpgradeOwner(t *testing.T, j *upgradeJob, want desktop.OwnerInfo) {
	t.Helper()
	owner, ok, err := desktop.ReadOwnerInfo(j.dir)
	if err != nil {
		t.Fatalf("reading competing owner's record: %v", err)
	}
	if !ok {
		t.Fatal("competing owner's record was removed")
	}
	got := desktop.OwnerInfo{PID: owner.PID, Role: owner.Role, Version: owner.Version}
	if got != want {
		t.Fatalf("competing owner's record was modified: got %+v, want %+v", got, want)
	}
}

func rewriteUpgradeOwnerRole(dir string, role upgradeOwnerRole) error {
	name := filepath.Join(dir, "owner.json")
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var owner desktop.OwnerInfo
	if err := json.Unmarshal(b, &owner); err != nil {
		return err
	}
	owner.Role = string(role)
	b, err = json.Marshal(owner)
	if err != nil {
		return err
	}
	return os.WriteFile(name, b, 0o600)
}

func TestAgentUpgradeLeavesMatchingAgentAlone(t *testing.T) {
	e, j := agentUpgradeFixture(t, "running", false)
	recordOwner(t, j.dir, j.pid, e.version)
	out := refresh(t, e)
	if out != "running\n" {
		t.Fatalf("already current matching agent: wanted running, got %q", out)
	}
	requireUntouchedUpgradeJob(t, j)
}

func requireUntouchedUpgradeJob(t *testing.T, j *upgradeJob) {
	t.Helper()
	for _, verb := range []upgradeLaunchVerb{"bootout", "bootstrap", "kickstart"} {
		if j.called(verb) {
			t.Fatalf("already current matching agent was disturbed by %s: %v", verb, j.calls)
		}
	}
}
