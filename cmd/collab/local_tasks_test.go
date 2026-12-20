package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestLocalAgentTaskUsageShowsSlicePressure(t *testing.T) {
	const slice = "sys/fs/cgroup/" + agentSlice + "/"
	root := fstest.MapFS{
		"proc/self/cgroup":     {Data: []byte("0::/" + agentSlice + "/session-17.scope\n")},
		slice + "pids.current": {Data: []byte("385\n")},
		slice + "pids.max":     {Data: []byte("675\n")},
		slice + "pids.peak":    {Data: []byte("676\n")},
	}
	got := readAgentTasks(root)
	if got == nil {
		t.Fatal("the agent slice was not found")
	}
	want := "Local agent task usage: 385 / 675 (peak 676). Warning: this slice has used at least 90% of its task limit."
	if got.String() != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	delete(root, slice+"pids.peak")
	got = readAgentTasks(root)
	if got.String() != "Local agent task usage: 385 / 675" {
		t.Fatalf("a kernel without pids.peak reported %q", got)
	}
}

func TestLocalAgentTaskUsageOmitsUnrelatedOrUnlimitedSlices(t *testing.T) {
	const slice = "sys/fs/cgroup/" + agentSlice + "/"
	root := fstest.MapFS{
		"proc/self/cgroup":     {Data: []byte("0::/user.slice/user-10010.slice/session-17.scope\n")},
		slice + "pids.current": {Data: []byte("385\n")},
		slice + "pids.max":     {Data: []byte("675\n")},
	}
	if got := readAgentTasks(root); got != nil {
		t.Fatalf("an unrelated slice reported %q", got)
	}
	root["proc/self/cgroup"].Data = []byte("0::/" + agentSlice + "\n")
	root[slice+"pids.max"].Data = []byte("max\n")
	if got := readAgentTasks(root); got != nil {
		t.Fatalf("an unlimited slice reported %q", got)
	}
}

func TestLocalAgentTaskUsageWarnsAtNinetyPercent(t *testing.T) {
	for _, current := range []int{1382, 1383} {
		tasks := agentTasks{taskCounts: taskCounts{Current: current, Limit: new(1536)}}
		if got := strings.Contains(tasks.String(), "Warning:"); got != (current == 1383) {
			t.Fatalf("warning = %t at %d / %d", got, current, *tasks.Limit)
		}
	}
}
