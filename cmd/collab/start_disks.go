package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Besides the agent home a sandbox can fill two more disks: its own, with
// /tmp on it, and the projects volume with the shared build caches. When
// one is full, builds and sessions fail with errors that don't say so
// (#783), so start and a new agent shell name it while there is still room.
// They only warn: a session may start, and nothing is deleted.

// diskSpace is how full the file system holding Path is. Two paths with one
// Dev share it.
type diskSpace struct {
	Path             string
	Dev, Free, Total uint64
}

// diskFunc reports path's file system; nil skips the check.
type diskFunc func(path string) (diskSpace, error)

const (
	sandboxDisk  = "/"
	projectsDisk = "/workspace"
	// lowSpaceMax is the free space at which no disk is low, however big.
	lowSpaceMax = 1 << 30
)

// lowSpace: less than a tenth of the disk is free, within limits that suit
// a small volume and a large one.
func lowSpace(free, total uint64) bool {
	return free < min(max(total/10, capacityWarn), lowSpaceMax)
}

// statDisk is the space on the file system holding path.
func statDisk(path string) (diskSpace, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return diskSpace{}, err
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(path, &fs); err != nil {
		return diskSpace{}, err
	}
	bsize := uint64(fs.Bsize) // a block size is never negative
	return diskSpace{Path: path, Dev: uint64(st.Dev), Free: fs.Bavail * bsize, Total: fs.Blocks * bsize}, nil
}

// reportDisks writes what's wrong with the sandbox's two disks. A machine
// where both are one file system has no sandbox volumes and isn't checked,
// and a disk that also holds home is left to the home's own report.
func reportDisks(probe diskFunc, home string, w io.Writer, who string) {
	if probe == nil {
		return
	}
	own, ownErr := probe(sandboxDisk)
	projects, projectsErr := probe(projectsDisk)
	if ownErr != nil || projectsErr != nil || own.Dev == projects.Dev {
		return
	}
	homeDisk, homeErr := probe(home)
	for _, d := range []struct {
		space  diskSpace
		name   string
		advise func(io.Writer)
	}{
		{own, "the sandbox's own disk", adviseOwnDisk},
		{projects, "the projects volume", adviseProjects},
	} {
		if homeErr == nil && d.space.Dev == homeDisk.Dev || !lowSpace(d.space.Free, d.space.Total) {
			continue
		}
		fmt.Fprintf(w, "%s: warning: %s is nearly full: %s free of %s in %s.\n", who, d.name, size(d.space.Free), size(d.space.Total), d.space.Path)
		d.advise(w)
	}
}

func adviseOwnDisk(w io.Writer) {
	fmt.Fprintln(w, "  Mostly build leftovers and old checkouts in /tmp. See the largest: du -xsh /tmp/* 2>/dev/null | sort -h | tail")
	fmt.Fprintln(w, "  Delete only what you know is finished; other agents use /tmp too.")
	fmt.Fprintln(w, "  To grow it, on the host: pairtask size plan --disk GIB, then pairtask size apply, which can end sessions.")
}

// sharedCaches are the build caches on the projects volume, as
// pairtask-cache.sh sets them up; the tools clear them there.
var sharedCaches = []cacheDir{
	{"go-build", "go clean -cache"},
	{"go-mod", "go clean -modcache"},
	{"npm", "npm cache clean --force"},
	{"pip", "pip cache purge"},
	{"uv", "uv cache clean"},
}

func adviseProjects(w io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), cacheSizing)
	defer cancel()
	fmt.Fprintln(w, "  Build caches are safe to clear while nothing builds; they refill as needed:")
	for _, c := range sharedCaches {
		dir := filepath.Join(cacheVolume, c.dir)
		if used := dirSize(ctx, dir); used > 0 {
			fmt.Fprintf(w, "    %s  %s  →  %s\n", dir, measured(ctx, used), c.clear)
		}
	}
	fmt.Fprintln(w, "  Everything else there is your projects.")
	fmt.Fprintln(w, "  To grow it, on the host: pairtask size plan --workspace GIB, then pairtask size apply, which can end sessions.")
}

// measured is n bytes for people, as a lower bound when time ran out.
func measured(ctx context.Context, n uint64) string {
	if ctx.Err() != nil {
		return "over " + size(n)
	}
	return size(n)
}
