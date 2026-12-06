package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/desktop"
)

// runningAgent answers launchctl as a loaded, running agent with pid; it
// records the calls.
type runningAgent struct {
	pid   string
	calls []string
	gone  bool // booted out, not yet bootstrapped again
	serves
}

// serves is the node a mock agent takes once launchctl starts it: its
// data folder and version, recorded as the owner.
type serves struct {
	dir, version string
}

func (s serves) start(pid int) {
	if s.dir == "" {
		return
	}
	data, _ := json.Marshal(desktop.OwnerInfo{PID: pid, Role: desktop.RoleAgent, Version: s.version, Since: time.Now()})
	_ = os.WriteFile(filepath.Join(s.dir, "owner.json"), data, 0o600)
}

func (r *runningAgent) run(args ...string) ([]byte, error) {
	r.calls = append(r.calls, strings.Join(args, " "))
	switch args[0] {
	case "print":
		if r.gone {
			return []byte("Could not find service"), errors.New("not loaded")
		}
		return []byte("gui/501/ai.pairtask.desktop = {\n\tstate = running\n\tpid = " + r.pid + "\n}\n"), nil
	case "bootout":
		r.gone = true // launchd tears the job down
	case "bootstrap":
		r.gone = false
		pid, _ := strconv.Atoi(r.pid)
		r.start(pid)
	}
	return nil, nil
}

func (r *runningAgent) restarted() bool {
	return strings.Contains(strings.Join(r.calls, "\n"), "bootstrap ")
}

// refreshEnv is an installed, running agent for a data folder, this build
// being version.
func refreshEnv(t *testing.T, r *runningAgent, version string) (agentEnv, string) {
	t.Helper()
	e := agentEnv{goos: "darwin", uid: 501, home: t.TempDir(), exe: "/Applications/Pairtask.app/Contents/MacOS/pairtask-desktop", version: version, launchctl: r.run}
	dir := t.TempDir()
	if err := e.writePlist(dir); err != nil {
		t.Fatal(err)
	}
	r.serves = serves{dir, version}
	return e, dir
}

func recordOwner(t *testing.T, dir string, pid int, version string) {
	t.Helper()
	data, _ := json.Marshal(desktop.OwnerInfo{PID: pid, Role: "agent", Version: version, Since: time.Now()})
	if err := os.WriteFile(filepath.Join(dir, "owner.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func refresh(t *testing.T, e agentEnv) string {
	t.Helper()
	var out bytes.Buffer
	if err := runAgent([]string{"refresh"}, e, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// stoppedAgent answers launchctl as a loaded agent with no process.
type stoppedAgent struct {
	calls   []string
	started bool // launchctl started it: it runs as process 7 now
	gone    bool // booted out, not yet bootstrapped again
	serves
}

// print is launchctl's view of the job: gone, running, or loaded without
// a process.
func (s *stoppedAgent) print() ([]byte, error) {
	switch {
	case s.gone:
		return []byte("Could not find service"), errors.New("not loaded")
	case s.started:
		return []byte("gui/501/ai.pairtask.desktop = {\n\tstate = running\n\tpid = 7\n}\n"), nil
	}
	return []byte("gui/501/ai.pairtask.desktop = {\n\tstate = not running\n}\n"), nil
}

func (s *stoppedAgent) run(args ...string) ([]byte, error) {
	s.calls = append(s.calls, strings.Join(args, " "))
	switch args[0] {
	case "print":
		return s.print()
	case "bootout":
		s.gone = true // launchd tears the job down
	case "bootstrap", "kickstart":
		s.started, s.gone = true, false
		s.start(7)
	}
	return nil, nil
}

func TestRefreshStartsAnAgentThatStopped(t *testing.T) {
	s := &stoppedAgent{}
	e := agentEnv{goos: "darwin", uid: 501, home: t.TempDir(), exe: "/Applications/Pairtask.app/Contents/MacOS/pairtask-desktop", version: "v0.0.0-new", launchctl: s.run}
	s.serves = serves{t.TempDir(), e.version}
	if err := e.writePlist(s.dir); err != nil {
		t.Fatal(err)
	}
	out := refresh(t, e)
	if !strings.HasPrefix(out, "restarted: the agent had stopped") || !slices.Contains(s.calls, "kickstart gui/501/ai.pairtask.desktop") {
		t.Fatalf("a stopped agent: %q, calls %v", out, s.calls)
	}
}

// oldPolicy rewrites the installed plist as installs before desktop#51 had
// it: restarted only after a failure.
func oldPolicy(t *testing.T, e agentEnv) {
	t.Helper()
	b, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatal(err)
	}
	old := bytes.Replace(b, []byte("<key>KeepAlive</key>\n\t<true/>"), []byte("<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>"), 1)
	if bytes.Equal(old, b) || alwaysRestarts(old) {
		t.Fatal("fixture: the plist's KeepAlive wasn't rewritten")
	}
	if err := os.WriteFile(e.plistPath(), old, 0o644); err != nil {
		t.Fatal(err)
	}
}

// migration is one refresh of an old-policy install: its data folder, the
// answer and the launchctl calls.
type migration struct {
	dir, out string
	calls    []string
}

// requireMigrated: the agent was put back with a plist that always restarts
// it, for the same data folder.
func requireMigrated(t *testing.T, e agentEnv, m migration) {
	t.Helper()
	dir, out, calls := m.dir, m.out, m.calls
	b, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "restarted: its login item restarted it only after a failure") {
		t.Fatalf("answer %q", out)
	}
	if !alwaysRestarts(b) || installedDir(b) != dir {
		t.Fatalf("plist not migrated for %s:\n%s", dir, b)
	}
	if !slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "bootstrap ") }) {
		t.Fatalf("not loaded again: %v", calls)
	}
}

func TestRefreshMigratesAStoppedAgentWithTheOldRestartPolicy(t *testing.T) {
	s := &stoppedAgent{}
	e := agentEnv{goos: "darwin", uid: 501, home: t.TempDir(), exe: "/Applications/Pairtask.app/Contents/MacOS/pairtask-desktop", version: "v0.0.0-new", launchctl: s.run}
	dir := t.TempDir()
	s.serves = serves{dir, e.version}
	if err := e.writePlist(dir); err != nil {
		t.Fatal(err)
	}
	oldPolicy(t, e)
	out := refresh(t, e)
	requireMigrated(t, e, migration{dir: dir, out: out, calls: s.calls})
}

func TestRefreshMigratesACurrentRunningAgentWithTheOldRestartPolicy(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, dir := refreshEnv(t, r, "v0.0.0-new")
	recordOwner(t, dir, 42, "v0.0.0-new")
	oldPolicy(t, e)
	out := refresh(t, e)
	requireMigrated(t, e, migration{dir: dir, out: out, calls: r.calls})
}

func TestRefreshLeavesACurrentAgentAlone(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, dir := refreshEnv(t, r, "v0.0.0-new")
	recordOwner(t, dir, 42, "v0.0.0-new")
	if out := refresh(t, e); out != "running\n" || r.restarted() {
		t.Fatalf("a current agent: %q, restarted %v", out, r.restarted())
	}
}

func TestRefreshRestartsAnAgentThatPredatesTheOwnerRecord(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, _ := refreshEnv(t, r, "v0.0.0-new")
	if out := refresh(t, e); !strings.HasPrefix(out, "restarted:") || !r.restarted() {
		t.Fatalf("an agent with no owner record: %q, calls %v", out, r.calls)
	}
}

func TestRefreshRestartsAnAgentOfAnotherVersion(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, dir := refreshEnv(t, r, "v0.0.0-new")
	recordOwner(t, dir, 42, "v0.0.0-old")
	if out := refresh(t, e); !strings.Contains(out, "v0.0.0-old") || !r.restarted() {
		t.Fatalf("an older agent: %q", out)
	}
}

func TestRefreshRestartsAnAgentThatDoesntServeTheNode(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, dir := refreshEnv(t, r, "v0.0.0-new")
	recordOwner(t, dir, 77, "v0.0.0-new")
	if out := refresh(t, e); !strings.HasPrefix(out, "restarted:") {
		t.Fatalf("an agent that isn't the owner: %q", out)
	}
}

func TestRefreshOfADevBuildChecksNoVersion(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, dir := refreshEnv(t, r, "dev")
	recordOwner(t, dir, 42, "v0.0.0-whatever")
	if out := refresh(t, e); out != "running\n" {
		t.Fatalf("a dev build restarted a running agent: %q", out)
	}
}

func TestRefreshReportsAnAgentThatIsntInstalled(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e := agentEnv{goos: "darwin", uid: 501, home: t.TempDir(), exe: "/x/pairtask-desktop", version: "v1", launchctl: r.run}
	if out := refresh(t, e); out != "not installed\n" || r.restarted() {
		t.Fatalf("no agent: %q", out)
	}
}

func TestRefreshChangesNothingWhenThePlistsFolderCantBeRead(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, _ := refreshEnv(t, r, "v0.0.0-new")
	plist, err := os.ReadFile(e.plistPath())
	if err != nil {
		t.Fatal(err)
	}
	odd := strings.Replace(string(plist), "<string>--dir</string>", "<string >--dir</string>", 1)
	if err := os.WriteFile(e.plistPath(), []byte(odd), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runAgent([]string{"refresh"}, e, &bytes.Buffer{}); err == nil {
		t.Fatal("a plist whose folder can't be read was refreshed")
	}
	if got, _ := os.ReadFile(e.plistPath()); string(got) != odd {
		t.Fatal("the plist was rewritten")
	}
	if strings.Contains(strings.Join(r.calls, "\n"), "bootout") {
		t.Fatalf("the running agent was stopped: %v", r.calls)
	}
}

func TestRefreshDoesntRestartOverAnUnreadableOwnerRecord(t *testing.T) {
	r := &runningAgent{pid: "42"}
	e, dir := refreshEnv(t, r, "v0.0.0-new")
	if err := os.WriteFile(filepath.Join(dir, "owner.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runAgent([]string{"refresh"}, e, &bytes.Buffer{}); err == nil || r.restarted() {
		t.Fatalf("an unreadable owner record: err %v, restarted %v", err, r.restarted())
	}
}
