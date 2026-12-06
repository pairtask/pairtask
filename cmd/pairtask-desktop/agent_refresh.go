package main

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/desktop"
)

// refresh is status, after putting the agent right: an app update replaces
// the program on disk, but launchd keeps the process the previous version
// started until logout, and an install from before desktop#51 restarts it
// only after a failure. Either is put back with this program and plist, as
// install would; a stopped agent is started; a current one is left alone.
// Whatever it restarts counts only once this version's agent runs the node
// (home Mac, 2026-12-05: an unloaded job left Claude Desktop's v1302 copy
// running the node through two app updates, unnoticed).
func (e agentEnv) refresh(out io.Writer) error {
	state := e.state()
	if state == "not installed" {
		fmt.Fprintln(out, state)
		return nil
	}
	job, err := e.installedJob(state)
	if err != nil {
		return err
	}
	why, err := e.whyReplace(job)
	if err != nil {
		e.note("refresh: %v; nothing was changed", err)
		return fmt.Errorf("agent refresh: %w; nothing was changed", err)
	}
	if why == "" {
		return e.keepRunning(job, out)
	}
	return e.restartFor(job, why, out)
}

// installedJob reads the installed login item in state: its plist and the
// data folder that plist serves, which must be absolute.
func (e agentEnv) installedJob(state string) (installedJob, error) {
	plist, err := os.ReadFile(e.plistPath())
	if err != nil {
		return installedJob{}, err
	}
	dir := installedDir(plist)
	if !filepath.IsAbs(dir) {
		return installedJob{}, fmt.Errorf("agent refresh: can't tell the data folder from %s; nothing was changed. Run `pairtask-desktop agent install` to set it up again", e.plistPath())
	}
	return installedJob{state: state, plist: plist, dir: dir}, nil
}

// restartFor puts the agent back for why, unless macOS has its login item
// disabled, and counts it only once this version runs the node.
func (e agentEnv) restartFor(job installedJob, why string, out io.Writer) error {
	e.note("refresh: %s (login item %s); replacing it", why, job.state)
	if e.disabled() {
		e.note("refresh: macOS has the login item disabled; nothing was changed")
		return fmt.Errorf("agent refresh: %s, but macOS has its login item disabled (launchctl print-disabled %s); nothing was changed. In Settings, turn \"Start Pairtask when I log in\" off and on again, or run `launchctl enable %s/%s` and reopen Pairtask", why, e.domain(), e.domain(), agentLabel)
	}
	if err := e.replace(job.dir); err != nil {
		e.note("refresh: %v", err)
		return err
	}
	if err := e.settled(job.dir); err != nil {
		e.note("refresh: started again, but %v", err)
		return fmt.Errorf("agent refresh: %s, so it was started again, but %w", why, err)
	}
	e.note("refresh: restarted: %s; it runs this version now", why)
	fmt.Fprintf(out, "restarted: %s; it runs this version now\n", why)
	return nil
}

// whyReplace is why the installed agent must be put back, or "": launchd
// doesn't run it, its plist runs another copy of the app or restarts it
// only after a failure, or it runs another build.
func (e agentEnv) whyReplace(job installedJob) (string, error) {
	exe := installedExe(job.plist)
	switch {
	case job.state == notLoadedState:
		return "its login item wasn't loaded", nil
	case exe != "" && exe != e.exe:
		return "its login item ran " + exe, nil
	case !alwaysRestarts(job.plist):
		return "its login item restarted it only after a failure", nil
	case job.state != "running":
		return "", nil
	}
	return e.stale(job.dir)
}

// installedJob is the login item as refresh finds it: launchd's state, its
// plist and the data folder that plist serves.
type installedJob struct {
	state string
	plist []byte
	dir   string
}

// installedExe is the program an installed agent's plist runs.
func installedExe(plist []byte) string {
	const key = "<key>ProgramArguments</key>"
	i := bytes.Index(plist, []byte(key))
	if i < 0 {
		return ""
	}
	rest := plist[i+len(key):]
	open, end := bytes.Index(rest, []byte("<string>")), bytes.Index(rest, []byte("</string>"))
	if open < 0 || end < open {
		return ""
	}
	return html.UnescapeString(strings.TrimSpace(string(rest[open+len("<string>") : end])))
}

// alwaysRestarts: the plist's KeepAlive restarts the agent whenever it exits.
var alwaysRestartsKey = regexp.MustCompile(`<key>KeepAlive</key>\s*<true/>`)

func alwaysRestarts(plist []byte) bool { return alwaysRestartsKey.Match(plist) }

// keepRunning answers for an agent that needs no replacing: running, or
// started again if it had stopped.
func (e agentEnv) keepRunning(job installedJob, out io.Writer) error {
	if job.state == stoppedState {
		return e.kickstart(job.dir, out)
	}
	fmt.Fprintln(out, "running")
	return nil
}

// kickstart starts a loaded agent whose process stopped, so the app never
// runs the node itself only because the agent exited (desktop#51).
func (e agentEnv) kickstart(dir string, out io.Writer) error {
	if b, err := e.launchctl("kickstart", e.domain()+"/"+agentLabel); err != nil {
		return fmt.Errorf("agent refresh: the agent had stopped and didn't start again: %s", strings.TrimSpace(string(b)))
	}
	if err := e.settled(dir); err != nil {
		return fmt.Errorf("agent refresh: the agent had stopped and was started again, but %w", err)
	}
	fmt.Fprintln(out, "restarted: the agent had stopped; it runs again")
	return nil
}

// stale is why the running agent isn't this build, or "" when it is. The
// node's owner record says which process runs it and its version; an agent
// from before that record has none. A record that can't be read is an
// error, never a reason to restart.
func (e agentEnv) stale(dir string) (string, error) {
	owner, ok, err := desktop.ReadOwnerInfo(dir)
	switch {
	case err != nil:
		return "", fmt.Errorf("the node's owner record can't be read: %w", err)
	case !ok:
		return "the running agent predates this version (it records no owner)", nil
	case owner.Role != desktop.RoleAgent:
		return "another copy of pairtask runs this node, not the agent", nil
	case !e.isAgent(owner.PID):
		return "the running agent isn't the copy serving this node", nil
	case e.version != "dev" && owner.Version != e.version:
		return fmt.Sprintf("the running agent was version %s", orUnknown(owner.Version)), nil
	}
	return "", nil
}

// isAgent: launchctl names the agent's process, and it is pid. A process
// launchctl doesn't name is never taken for the agent (codex-1).
func (e agentEnv) isAgent(pid int) bool {
	return pid > 0 && e.agentPID() == pid
}

// pidLine is launchctl print's line for the job's process.
var pidLine = regexp.MustCompile(`(?m)^\s*pid = (\d+)\s*$`)

// agentPID is the running agent's process ID, or 0 if launchctl doesn't say.
func (e agentEnv) agentPID() int {
	b, err := e.launchctl("print", e.domain()+"/"+agentLabel)
	if err != nil {
		return 0
	}
	m := pidLine.FindSubmatch(b)
	if m == nil {
		return 0
	}
	pid, _ := strconv.Atoi(string(m[1]))
	return pid
}

func orUnknown(v string) string {
	if v == "" {
		return "unknown"
	}
	return v
}

// agentSettle is how long a restarted agent has to take the node: a copy
// running it hands it over within a second of the agent asking (yieldPoll).
const agentSettle = 10 * time.Second

// settlePoll is how often refresh looks at the owner record meanwhile.
const settlePoll = 100 * time.Millisecond

// settled waits until this version's agent runs dir's node, as the owner
// record says, or says who runs it instead.
func (e agentEnv) settled(dir string) error {
	wait := e.settle
	if wait <= 0 {
		wait = agentSettle
	}
	deadline := time.Now().Add(wait)
	for {
		owner, err := recordedOwner(dir)
		if err == nil && e.runsNode(owner) {
			return nil
		}
		if time.Now().After(deadline) {
			return notSettled(owner, err)
		}
		time.Sleep(settlePoll)
	}
}

// errNoOwner: no copy of pairtask has recorded running the node.
var errNoOwner = errors.New("no copy of pairtask runs this Mac's node yet")

// recordedOwner is the node's owner record, errNoOwner when there is none.
func recordedOwner(dir string) (desktop.OwnerInfo, error) {
	owner, ok, err := desktop.ReadOwnerInfo(dir)
	switch {
	case err != nil:
		return owner, fmt.Errorf("the node's owner record can't be read: %w", err)
	case !ok:
		return owner, errNoOwner
	}
	return owner, nil
}

// runsNode: owner is this build's agent, the process launchd runs.
func (e agentEnv) runsNode(owner desktop.OwnerInfo) bool {
	current := e.version == "dev" || owner.Version == e.version
	return owner.Role == desktop.RoleAgent && current && e.isAgent(owner.PID)
}

// notSettled is who runs the node instead of this version's agent.
func notSettled(owner desktop.OwnerInfo, err error) error {
	switch {
	case err != nil:
		return err
	case owner.Role != desktop.RoleAgent:
		return fmt.Errorf("another copy of pairtask (version %s, process %d) still runs this Mac's node", orUnknown(owner.Version), owner.PID)
	}
	return fmt.Errorf("this Mac's node is still run by agent %s (process %d)", orUnknown(owner.Version), owner.PID)
}
