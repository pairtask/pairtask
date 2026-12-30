package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const gib = 1 << 30

func TestLowSpaceFitsSmallAndLargeDisks(t *testing.T) {
	for _, tc := range []struct {
		free, total uint64
		want        bool
	}{
		{256 << 20, 2 * gib, false},
		{256<<20 - 1, 2 * gib, true},
		{gib - 1, 10 * gib, true},
		{gib, 10 * gib, false},
		{gib, 460 * gib, false}, // a big disk isn't low with 1 GiB left
		{gib - 1, 460 * gib, true},
	} {
		if got := lowSpace(tc.free, tc.total); got != tc.want {
			t.Errorf("%d free of %d: low %v, want %v", tc.free, tc.total, got, tc.want)
		}
	}
}

// disks is a probe over fixed answers; a path without one fails.
func disks(spaces ...diskSpace) diskFunc {
	return func(path string) (diskSpace, error) {
		for _, s := range spaces {
			if s.Path == path {
				return s, nil
			}
		}
		return diskSpace{}, errors.New("no such path")
	}
}

func TestReportDisksNamesOnlyTheLowOnes(t *testing.T) {
	useCacheVolume(t, filepath.Join(t.TempDir(), ".cache"))
	writeCapacityFile(t, capacityFile{filepath.Join(cacheVolume, "go-build", "a"), "artifact"})
	low, fine := uint64(700<<20), uint64(5*gib)
	at := func(path string, dev, free uint64) diskSpace { return diskSpace{path, dev, free, 11 * gib} }
	for _, tc := range []struct {
		name      string
		probe     diskFunc
		own, proj bool
	}{
		{"both fine", disks(at("/", 1, fine), at("/workspace", 2, fine), at("/home", 3, fine)), false, false},
		{"own disk low", disks(at("/", 1, low), at("/workspace", 2, fine), at("/home", 3, fine)), true, false},
		{"projects low", disks(at("/", 1, fine), at("/workspace", 2, low), at("/home", 3, fine)), false, true},
		{"home on the own disk", disks(at("/", 1, low), at("/workspace", 2, low), at("/home", 1, low)), false, true},
		{"home unknown", disks(at("/", 1, low), at("/workspace", 2, fine)), true, false},
		{"no sandbox volumes", disks(at("/", 1, low), at("/workspace", 1, low), at("/home", 3, low)), false, false},
		{"no projects folder", disks(at("/", 1, low), at("/home", 3, low)), false, false},
		{"no probe", nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			reportDisks(tc.probe, "/home", &out, "pairtask")
			if got := strings.Contains(out.String(), "the sandbox's own disk is nearly full: 700 MiB free of 11.0 GiB in /."); got != tc.own {
				t.Errorf("own disk named %v, want %v: %s", got, tc.own, out.String())
			}
			if got := strings.Contains(out.String(), "the projects volume is nearly full"); got != tc.proj {
				t.Errorf("projects named %v, want %v: %s", got, tc.proj, out.String())
			}
			if got := strings.Contains(out.String(), "go clean -cache"); got != tc.proj {
				t.Errorf("cache advice %v, want %v", got, tc.proj)
			}
		})
	}
}

func TestStartWarnsAboutAFullDiskAndLaunches(t *testing.T) {
	var stderr bytes.Buffer
	called := false
	rt := startRuntime{Layout: startTestLayout(t), Stdout: &bytes.Buffer{}, Stderr: &stderr,
		Disks: disks(diskSpace{"/", 1, 0, 11 * gib}, diskSpace{"/workspace", 2, 5 * gib, 10 * gib}),
		Exec:  func(string, []string, []string) error { called = true; return nil }}
	if code := runStart([]string{"codex"}, rt); code != 0 || !called {
		t.Fatalf("start exit = %d, executed = %v; want launch", code, called)
	}
	assertCapacityText(t, stderr.String(), "pairtask start: warning", "0 MiB free", "/tmp", "pairtask size plan --disk")
}
