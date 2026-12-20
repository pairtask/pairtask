package main

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

const agentSlice = "user.slice/user-1001.slice"

// statusOutput adds CLI-local observations without changing the broker reply.
type statusOutput struct {
	protocol.StatusSnapshot
	LocalAgentTasks *agentTasks `json:"local_agent_tasks,omitempty"`
}

type agentTasks struct {
	taskCounts
	Scopes map[string]*taskCounts `json:"scopes,omitempty"`
}

type taskCounts struct {
	Current     int  `json:"current"`
	Limit       *int `json:"limit,omitempty"`
	Unlimited   bool `json:"unlimited,omitempty"`
	Peak        *int `json:"peak,omitempty"`
	LimitEvents *int `json:"limit_events,omitempty"`
}

const cgroups = "sys/fs/cgroup"

var loginScope = regexp.MustCompile(`^session-[a-zA-Z0-9]+\.scope$`)

func localAgentTasks() *agentTasks {
	return readAgentTasks(os.DirFS("/"))
}

func readAgentTasks(root fs.FS) *agentTasks {
	group, err := fs.ReadFile(root, "proc/self/cgroup")
	if err != nil {
		return nil
	}
	session, ok := agentSession(string(group))
	if !ok {
		return nil
	}
	subtree := subtreeEventsEnabled(root)
	counts := readTaskCounts(root, agentSlice, subtree)
	if counts == nil {
		return nil
	}
	if counts.Limit == nil || *counts.Limit == 0 {
		return nil
	}
	scopes := map[string]string{"users": "user.slice", "container": ""}
	if loginScope.MatchString(session) {
		scopes["session"] = agentSlice + "/" + session
	}
	return &agentTasks{taskCounts: *counts, Scopes: relatedCounts(root, scopes, subtree)}
}

// With pids_localevents both event files count failures at the caller,
// even when an ancestor enforced the limit. Don't infer subtree counts.
func subtreeEventsEnabled(root fs.FS) bool {
	mounts, err := fs.ReadFile(root, "proc/self/mounts")
	if err != nil {
		return false
	}
	found := false
	for line := range strings.SplitSeq(string(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 6 || fields[1] != "/"+cgroups {
			continue
		}
		if found || fields[2] != "cgroup2" {
			return false // the visible mount is ambiguous or has another type
		}
		if slices.Contains(strings.Split(fields[3], ","), "pids_localevents") {
			return false
		}
		found = true
	}
	return found
}

// A process may belong directly to the slice or to a service rather than
// a login session. Never follow an arbitrary path or report its name.
func agentSession(groups string) (string, bool) {
	const prefix = "0::/" + agentSlice + "/"
	for line := range strings.SplitSeq(groups, "\n") {
		if rest, ok := strings.CutPrefix(line+"/", prefix); ok {
			session, _, _ := strings.Cut(rest, "/")
			return session, true
		}
	}
	return "", false
}

func relatedCounts(root fs.FS, scopes map[string]string, subtree bool) map[string]*taskCounts {
	out := make(map[string]*taskCounts)
	for label, scope := range scopes {
		if counts := readTaskCounts(root, scope, subtree); counts != nil {
			out[label] = counts
		}
	}
	return out
}

func readTaskCounts(root fs.FS, scope string, subtree bool) *taskCounts {
	read := func(name string) string {
		data, err := fs.ReadFile(root, path.Join(cgroups, scope, "pids."+name))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	current := taskCount(read("current"))
	if current == nil {
		return nil
	}
	limit := read("max")
	// Older kernels expose only pids.events, with local-only semantics.
	var events *int
	if subtree && limitEvents(read("events.local")) != nil {
		events = limitEvents(read("events"))
	}
	return &taskCounts{
		Current:     *current,
		Limit:       taskCount(limit),
		Unlimited:   limit == "max",
		Peak:        taskCount(read("peak")),
		LimitEvents: events,
	}
}

func taskCount(value string) *int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// pids.events is a flat keyed file. A missing, malformed or repeated max
// entry says nothing about whether the kernel counted a limit hit.
func limitEvents(events string) *int {
	var count *int
	for line := range strings.SplitSeq(events, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "max" {
			continue
		}
		if len(fields) != 2 || count != nil {
			return nil
		}
		count = taskCount(fields[1])
		if count == nil {
			return nil
		}
	}
	return count
}

func (t agentTasks) String() string {
	limit := *t.Limit // readAgentTasks only returns a bounded agent slice.
	line := fmt.Sprintf("Local agent task usage: %d / %d", t.Current, limit)
	high := t.Current
	if t.Peak != nil {
		line += fmt.Sprintf(" (peak %d)", *t.Peak)
		high = max(high, *t.Peak)
	}
	if t.LimitEvents != nil {
		line += fmt.Sprintf(" · limit events %d", *t.LimitEvents)
	}
	if high >= limit-limit/10 {
		line += ". Warning: this slice has used at least 90% of its task limit."
	}
	return line
}
