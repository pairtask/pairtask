package main

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

func pressureFixture() fstest.MapFS {
	root := fstest.MapFS{
		"proc/self/cgroup": {Data: []byte("0::/" + agentSlice + "/session-188.scope/subgroup\n")},
		"proc/self/mounts": {Data: []byte("proc /proc proc rw 0 0\nnone /sys/fs/cgroup cgroup2 ro,nsdelegate 0 0\n")},
	}
	for path, values := range map[string][]string{
		"":                                 {"491", "2048", "902", "max 2"},
		"user.slice/":                      {"432", "max", "729", "max 1"},
		agentSlice + "/":                   {"385", "675", "676", "max 0"},
		agentSlice + "/session-188.scope/": {"41", "max", "195", "max 0"},
	} {
		for i, key := range []string{"current", "max", "peak", "events"} {
			root["sys/fs/cgroup/"+path+"pids."+key] = &fstest.MapFile{Data: []byte(values[i] + "\n")}
		}
		root["sys/fs/cgroup/"+path+"pids.events.local"] = &fstest.MapFile{Data: []byte("max 0\n")}
	}
	return root
}

func TestLocalAgentTaskUsageOmitsForkFailuresCountedOnlyAtTheChild(t *testing.T) {
	const child = "sys/fs/cgroup/" + agentSlice + "/session-188.scope/pids.events"
	root := pressureFixture()
	root[child].Data = []byte("max 5\n")
	for key := range root {
		if strings.HasSuffix(key, "pids.events.local") {
			delete(root, key) // an older kernel records failures only at the fork site
		}
	}
	checkUnavailableTaskEvents(t, root)
}

func TestLocalAgentTaskUsageRejectsLocalOnlyOrUnknownMounts(t *testing.T) {
	for _, line := range []string{
		"none /sys/fs/cgroup cgroup2 ro,pids_localevents,nsdelegate 0 0",
		"none /sys/fs/cgroup cgroup ro 0 0",
		"none /sys/fs/cgroup cgroup2 ro 0 0\ntmpfs /sys/fs/cgroup tmpfs ro 0 0",
		"none /other cgroup2 rw 0 0",
		"none /sys/fs/cgroup cgroup2",
		"",
	} {
		root := pressureFixture()
		if line == "" {
			delete(root, "proc/self/mounts")
		} else {
			root["proc/self/mounts"].Data = []byte(line + "\n")
		}
		checkUnavailableTaskEvents(t, root)
	}
}

func checkUnavailableTaskEvents(t *testing.T, root fstest.MapFS) {
	t.Helper()
	line, body := readAgentTasks(root).String(), pressureJSON(t, root)
	if strings.Contains(line, "limit events") || strings.Contains(body, "limit_events") {
		t.Fatalf("local fork failures shown as subtree counts: %q, %s", line, body)
	}
	if !strings.Contains(line, "385 / 675 (peak 676). Warning:") || !strings.Contains(body, `"session"`) {
		t.Fatalf("lost other counters: %q, %s", line, body)
	}
}

func TestLocalAgentTaskUsageRequiresLocalCountersForEachScope(t *testing.T) {
	root := pressureFixture()
	root["sys/fs/cgroup/"+agentSlice+"/pids.events.local"].Data = []byte("max bad\n")
	delete(root, "sys/fs/cgroup/user.slice/pids.events.local")
	got := readAgentTasks(root)
	if got.LimitEvents != nil || got.Scopes["users"].LimitEvents != nil {
		t.Fatalf("unverified counter reported: %s", pressureJSON(t, root))
	}
	for scope, want := range map[string]int{"session": 0, "container": 2} {
		count := got.Scopes[scope].LimitEvents
		if count == nil || *count != want {
			t.Fatalf("expected %d events for %s: %s", want, scope, pressureJSON(t, root))
		}
	}
}

func pressureJSON(t *testing.T, root fstest.MapFS) string {
	t.Helper()
	data, err := json.Marshal(readAgentTasks(root))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLocalAgentTaskUsageSeparatesPeakFromLimitEvents(t *testing.T) {
	root := pressureFixture()
	got := readAgentTasks(root).String()
	for _, want := range []string{"385 / 675", "peak 676", "limit events 0", "Warning:"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing %q", got, want)
		}
	}
}

func TestLocalAgentTaskUsageJSONKeepsScopesSeparate(t *testing.T) {
	root := pressureFixture()
	body := pressureJSON(t, root)
	if strings.Contains(body, "session-188") || strings.Contains(body, "subgroup") {
		t.Fatalf("raw cgroup path in JSON: %s", body)
	}
	var status struct {
		Events *int                      `json:"limit_events"`
		Scopes map[string]map[string]any `json:"scopes"`
	}
	if err := json.Unmarshal([]byte(body), &status); err != nil {
		t.Fatal(err)
	}
	if status.Events == nil || *status.Events != 0 {
		t.Fatalf("missing measured zero: %s", body)
	}
	checkScopes(t, status.Scopes)
}

func checkScopes(t *testing.T, scopes map[string]map[string]any) {
	t.Helper()
	for key, want := range map[string]float64{"session": 0, "users": 1, "container": 2} {
		if scopes[key]["limit_events"] != want {
			t.Fatalf("wrong %s events: %v", key, scopes)
		}
	}
	if scopes["session"]["unlimited"] != true || scopes["container"]["limit"] != float64(2048) {
		t.Fatalf("unlimited and finite scopes mistaken: %v", scopes)
	}
}

func TestLocalAgentTaskUsageDoesNotFollowAServicePath(t *testing.T) {
	for _, suffix := range []string{"", "/session-188.scope.bak", "/service/session-188.scope", "/../session-188.scope"} {
		root := pressureFixture()
		root["proc/self/cgroup"].Data = []byte("0::/" + agentSlice + suffix + "\n")
		if strings.Contains(pressureJSON(t, root), `"session"`) {
			t.Fatalf("a non-login path produced session counters: %q", suffix)
		}
	}
}

func TestLocalAgentTaskUsageKeepsZeroAndUnknownScopeLimitsDistinct(t *testing.T) {
	root := pressureFixture()
	const key = "sys/fs/cgroup/user.slice/pids.max"
	root[key] = &fstest.MapFile{Data: []byte("0\n")}
	if !strings.Contains(pressureJSON(t, root), `"limit":0`) {
		t.Fatal("a measured zero limit was lost")
	}
	delete(root, key)
	if strings.Contains(pressureJSON(t, root), `"limit":0`) {
		t.Fatal("missing limit shown as zero")
	}
}

func TestLocalAgentTaskUsageNeverInventsAZero(t *testing.T) {
	root := pressureFixture()
	const key = "sys/fs/cgroup/" + agentSlice + "/pids.events"
	for _, bad := range []string{"", "max -1", "max 0\nmax 9", "other 0", "max 1 extra", "max \x1b[2J"} {
		root[key] = &fstest.MapFile{Data: []byte(bad)}
		if strings.Contains(readAgentTasks(root).String(), "limit events") {
			t.Fatalf("bad event count shown for %q", bad)
		}
	}
	root[key] = &fstest.MapFile{Data: []byte("other 14\nmax 7\n")}
	if !strings.Contains(readAgentTasks(root).String(), "limit events 7") {
		t.Fatal("missed the named counter")
	}
	delete(root, "sys/fs/cgroup/user.slice/pids.current")
	if strings.Contains(pressureJSON(t, root), `"users"`) {
		t.Fatal("an unavailable parent should be absent")
	}
}
