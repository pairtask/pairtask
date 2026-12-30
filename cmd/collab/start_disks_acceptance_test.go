package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var lowDiskThresholds = []struct {
	name             string
	total, threshold uint64
}{
	{"floor", 1 << 30, 256 << 20},
	{"proportional", 5 << 30, 512 << 20},
	{"ten GiB", 10 << 30, 1 << 30},
	{"ceiling", 40 << 30, 1 << 30},
}

func TestHomeCapacityAcceptanceScalesWithVolume(t *testing.T) {
	home := t.TempDir()
	useCacheVolume(t, t.TempDir())
	for _, tc := range lowDiskThresholds {
		t.Run(tc.name, func(t *testing.T) {
			for _, free := range []uint64{tc.threshold - 1, tc.threshold} {
				var report bytes.Buffer
				refused := reportCapacity(func() (homeSpace, error) {
					return homeSpace{Path: home, Free: free, Total: tc.total}, nil
				}, &report, "pairtask")
				if refused || (report.Len() > 0) != (free < tc.threshold) {
					t.Errorf("free %d of %d, refused = %t, report = %q", free, tc.total, refused, report.String())
				}
			}
		})
	}
}

// diskFixture models the three mounts without reading real filesystem usage.
type diskFixture map[string]diskSpace

func sandboxDisks(t *testing.T, home string) diskFixture {
	t.Helper()
	useCacheVolume(t, filepath.Join(t.TempDir(), "workspace", ".cache"))
	return diskFixture{
		"/":          {Path: "/", Dev: 1, Total: 10 << 30, Free: 41 << 20},
		"/workspace": {Path: "/workspace", Dev: 2, Total: 5 << 30, Free: 23 << 20},
		home:         {Path: home, Dev: 3, Total: 10 << 30, Free: 2 << 30},
	}
}

func (disks diskFixture) probe(path string) (diskSpace, error) {
	d, ok := disks[path]
	if !ok {
		return diskSpace{}, os.ErrNotExist
	}
	return d, nil
}

func (disks diskFixture) report(home string) string {
	var out bytes.Buffer
	reportDisks(disks.probe, home, &out, "pairtask")
	return out.String()
}

func TestDisksAcceptanceNeedsSeparateVolumes(t *testing.T) {
	home := t.TempDir()
	for _, path := range []string{"/", "/workspace"} {
		disks := sandboxDisks(t, home)
		delete(disks, path)
		if msg := disks.report(home); msg != "" {
			t.Errorf("unavailable %s produced warning %q", path, msg)
		}
	}
	disks := sandboxDisks(t, home)
	projects := disks["/workspace"]
	projects.Dev = disks["/"].Dev
	disks["/workspace"] = projects
	if msg := disks.report(home); msg != "" {
		t.Errorf("single device produced warning %q", msg)
	}
}

func TestDisksAcceptanceSkipsHomeDevice(t *testing.T) {
	home := t.TempDir()
	for _, tc := range []struct {
		mount, keep, omit string
	}{
		{"/", "23 MiB", "41 MiB"},
		{"/workspace", "41 MiB", "23 MiB"},
	} {
		t.Run(tc.mount, func(t *testing.T) {
			disks := sandboxDisks(t, home)
			shared := disks[tc.mount]
			shared.Path = home
			disks[home] = shared
			msg := disks.report(home)
			if strings.Count(msg, tc.keep) != 1 || strings.Contains(msg, tc.omit) {
				t.Fatalf("shared %s with home, expected only %s, got %q", tc.mount, tc.keep, msg)
			}
		})
	}
}

func TestDisksAcceptanceWarnsOnlyBelowThreshold(t *testing.T) {
	home := t.TempDir()
	for _, tc := range lowDiskThresholds {
		t.Run(tc.name, func(t *testing.T) {
			disks := sandboxDisks(t, home)
			for _, free := range []uint64{tc.threshold - 1, tc.threshold} {
				disks["/"] = diskSpace{Path: "/", Dev: 1, Total: tc.total, Free: free}
				disks["/workspace"] = diskSpace{Path: "/workspace", Dev: 2, Total: tc.total, Free: free}
				msg := disks.report(home)
				if free < tc.threshold {
					assertCapacityText(t, msg, "/tmp", "/workspace")
				} else if msg != "" {
					t.Errorf("warning at threshold %d of %d: %s", free, tc.total, msg)
				}
			}
		})
	}
}

func TestDisksAcceptanceFullBuildDisksStillLaunch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	disks := sandboxDisks(t, home)
	for _, path := range []string{"/", "/workspace"} {
		disk := disks[path]
		disk.Free = 0
		disks[path] = disk
	}
	var stderr bytes.Buffer
	called := false
	rt := startRuntime{Layout: startTestLayout(t), Stdout: &bytes.Buffer{}, Stderr: &stderr, Disks: disks.probe,
		Capacity: func() (homeSpace, error) { return homeSpace{Path: home, Free: 2 << 30, Total: 10 << 30}, nil },
		Exec:     func(string, []string, []string) error { called = true; return nil },
	}
	if code := runStart([]string{"codex"}, rt); code != 0 || !called {
		t.Fatalf("start exit %d, launched=%t: %s", code, called, stderr.String())
	}
	msg := stderr.String()
	assertCapacityText(t, msg, "pairtask start", "/tmp", "/workspace")
	if strings.Count(msg, "0 MiB free") != 2 {
		t.Errorf("want one warning for each full disk: %s", msg)
	}
}

func TestDisksAcceptanceExplainsRecovery(t *testing.T) {
	home := t.TempDir()
	disks := sandboxDisks(t, home)
	msg := disks.report(home)
	assertCapacityText(t, msg, "pairtask", "41 MiB free of 10.0 GiB", "/tmp", "--disk", "23 MiB free of 5.0 GiB", "/workspace", "--workspace")
	if strings.Contains(msg, "go clean") {
		t.Errorf("suggested clearing missing caches: %s", msg)
	}
}

func TestDisksAcceptanceListsOnlyPresentCachesAndLeavesThemIntact(t *testing.T) {
	home := t.TempDir()
	disks := sandboxDisks(t, home)
	for _, tc := range []struct {
		name, command string
	}{
		{"go-build", "go clean -cache"},
		{"go-mod", "go clean -modcache"},
		{"npm", "npm cache clean --force"},
		{"pip", "pip cache purge"},
		{"uv", "uv cache clean"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useCacheVolume(t, filepath.Join(t.TempDir(), "workspace", ".cache"))
			cache := capacityFile{filepath.Join(cacheVolume, tc.name, "artifact"), strings.Repeat("x", 2<<20)}
			keep := capacityFile{filepath.Join(cacheVolume, "private", "state"), "keep"}
			writeCapacityFile(t, cache)
			writeCapacityFile(t, keep)
			msg := disks.report(home)
			assertCapacityText(t, msg, tc.name, "2 MiB", tc.command)
			if strings.Contains(msg, "private") {
				t.Errorf("unknown cache appeared in recovery: %s", msg)
			}
			assertCapacityFile(t, cache)
			assertCapacityFile(t, keep)
		})
	}
}

func TestDisksAcceptanceReportsOnlyLowDisk(t *testing.T) {
	home := t.TempDir()
	for _, tc := range []struct {
		healthy, want string
	}{
		{"/", "23 MiB free"},
		{"/workspace", "41 MiB free"},
	} {
		disks := sandboxDisks(t, home)
		good := disks[tc.healthy]
		good.Free = 2 << 30
		disks[tc.healthy] = good
		msg := disks.report(home)
		if !strings.Contains(msg, tc.want) || strings.Count(msg, " free of ") != 1 {
			t.Errorf("healthy %s, expected just %s, got %q", tc.healthy, tc.want, msg)
		}
	}
}
