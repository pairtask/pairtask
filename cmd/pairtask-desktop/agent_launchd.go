package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// launchd tears a job down after `bootout` returns, not before: a
// `bootstrap` right after can fail with "5: Input/output error", and the
// login item is then left installed but not loaded. That happened on the
// operator's Mac when 1.1371.0 replaced 1.1341.0 (2026-12-06). So a
// replacement waits for the old job to be gone, retries its bootstrap, and
// writes each decision where the operator can read it.

// teardownWait bounds the wait for a booted-out job to disappear.
const teardownWait = 3 * time.Second

// bootstrapTries and bootstrapBackoff: four tries, 0.25 s more each time.
const (
	bootstrapTries   = 4
	bootstrapBackoff = 250 * time.Millisecond
)

// awaitGone waits until launchd no longer knows the agent's job. Still
// there after the bound is an error, so nothing is written or bootstrapped
// over a job that is still loaded (codex-1).
func (e agentEnv) awaitGone() error {
	deadline := time.Now().Add(teardownWait)
	for {
		if _, err := e.launchctl("print", e.domain()+"/"+agentLabel); err != nil {
			return nil
		}
		if time.Now().After(deadline) {
			e.note("the old job was still loaded %s after bootout", teardownWait)
			return fmt.Errorf("agent: the background agent was asked to stop but is still loaded after %s; nothing was changed. Try again in a moment", teardownWait)
		}
		time.Sleep(settlePoll)
	}
}

// enable clears a macOS "disabled" mark on the login item. Only an
// explicit install does this, never a refresh.
func (e agentEnv) enable() {
	if b, err := e.launchctl("enable", e.domain()+"/"+agentLabel); err != nil {
		e.note("enable: %s", strings.TrimSpace(string(b)))
	}
}

// bootstrap loads the installed plist, trying again while launchd is still
// letting go of the job it replaces. The last answer is what it says.
func (e agentEnv) bootstrap() ([]byte, error) {
	var b []byte
	var err error
	for try := 1; try <= bootstrapTries; try++ {
		if b, err = e.launchctl("bootstrap", e.domain(), e.plistPath()); err == nil {
			return b, nil
		}
		e.note("bootstrap try %d of %d failed: %s", try, bootstrapTries, strings.TrimSpace(string(b)))
		if try < bootstrapTries {
			time.Sleep(bootstrapBackoff * time.Duration(try))
		}
	}
	return b, err
}

// disabledLabel finds the agent in `launchctl print-disabled`'s list as
// disabled.
var disabledLabel = regexp.MustCompile(`"` + regexp.QuoteMeta(agentLabel) + `"\s*=>\s*(disabled|true)`)

// disabled: macOS has the agent's login item disabled. A refresh never
// overrides that; it says so instead.
func (e agentEnv) disabled() bool {
	b, err := e.launchctl("print-disabled", e.domain())
	return err == nil && disabledLabel.Match(b)
}

// note appends one line to the agent's log, beside the daemon's own lines,
// so what a refresh decided is there to read after the fact. Best effort.
func (e agentEnv) note(format string, args ...any) {
	logs := filepath.Join(e.home, "Library", "Logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(logs, "pairtask-desktop.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s agent: %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
}
