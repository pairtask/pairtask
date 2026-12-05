package main

import (
	"fmt"
	"io/fs"
	"os"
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
	Current int  `json:"current"`
	Limit   int  `json:"limit"`
	Peak    *int `json:"peak,omitempty"`
}

func localAgentTasks() *agentTasks {
	return readAgentTasks(os.DirFS("/"))
}

func readAgentTasks(root fs.FS) *agentTasks {
	group, err := fs.ReadFile(root, "proc/self/cgroup")
	if err != nil || !inAgentSlice(string(group)) {
		return nil
	}
	current := taskCount(root, "pids.current")
	if current == nil {
		return nil
	}
	limit := taskCount(root, "pids.max")
	if limit == nil || *limit == 0 {
		return nil
	}
	return &agentTasks{Current: *current, Limit: *limit, Peak: taskCount(root, "pids.peak")}
}

func inAgentSlice(groups string) bool {
	const prefix = "0::/" + agentSlice + "/"
	for line := range strings.SplitSeq(groups, "\n") {
		if strings.HasPrefix(line+"/", prefix) {
			return true
		}
	}
	return false
}

func taskCount(root fs.FS, name string) *int {
	data, err := fs.ReadFile(root, "sys/fs/cgroup/"+agentSlice+"/"+name)
	if err != nil {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

func (t agentTasks) String() string {
	line := fmt.Sprintf("Local agent task usage: %d / %d", t.Current, t.Limit)
	high := t.Current
	if t.Peak != nil {
		line += fmt.Sprintf(" (peak %d)", *t.Peak)
		high = max(high, *t.Peak)
	}
	if high >= t.Limit-t.Limit/10 {
		line += ". Warning: this slice has used at least 90% of its task limit."
	}
	return line
}
