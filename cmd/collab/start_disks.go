package main

import (
	"context"
	"fmt"
	"os"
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

// disks writes what's wrong with the sandbox's two disks. A disk that also
// holds home is left to the home's own report.
func (r spaceReport) disks(probe diskFunc, home string) {
	own, projects, ok := ownAndProjects(probe)
	if !ok {
		return
	}
	for _, d := range []struct {
		space  diskSpace
		name   string
		advise func()
	}{
		{own, "the sandbox's own disk", r.adviseOwnDisk},
		{projects, "the projects volume", r.adviseProjects},
	} {
		if lowSpace(d.space.Free, d.space.Total) && !d.space.holds(probe, home) {
			fmt.Fprintf(r.w, "%s: warning: %s (%s) is nearly full.\n", r.who, d.name, d.space.Path)
			fmt.Fprintf(r.w, "  %s free of %s. When it is full, builds and agents can fail.\n", size(d.space.Free), size(d.space.Total))
			d.advise()
		}
	}
}

// ownAndProjects are the sandbox's own disk and the projects volume; false
// on a machine without them, where both paths are one file system or a
// probe fails.
func ownAndProjects(probe diskFunc) (own, projects diskSpace, ok bool) {
	if probe == nil {
		return own, projects, false
	}
	own, err := probe(sandboxDisk)
	if err != nil {
		return own, projects, false
	}
	projects, err = probe(projectsDisk)
	return own, projects, err == nil && own.Dev != projects.Dev
}

// holds: path is known to be on this disk.
func (d diskSpace) holds(probe diskFunc, path string) bool {
	at, err := probe(path)
	return err == nil && at.Dev == d.Dev
}

func (r spaceReport) adviseOwnDisk() {
	fmt.Fprintln(r.w, "  Usually it's build leftovers and old checkouts in /tmp.")
	fmt.Fprintln(r.w, "  List them, largest last: du -xsh /tmp/* 2>/dev/null | sort -h | tail")
	fmt.Fprintln(r.w, "  Delete only what you know is finished; other agents use /tmp too.")
	r.adviseGrowth("--disk")
}

// sharedCache is a build cache on the projects volume, as pairtask-cache.sh
// sets it up: its folder there, the variable that names it to its tool and
// the command that clears it.
type sharedCache struct{ dir, env, clear string }

var sharedCaches = []sharedCache{
	{"go-build", "GOCACHE", "go clean -cache"},
	{"go-mod", "GOMODCACHE", "go clean -modcache"},
	{"npm", "npm_config_cache", "npm cache clean --force"},
	{"pip", "PIP_CACHE_DIR", "pip cache purge"},
	{"uv", "UV_CACHE_DIR", "uv cache clean"},
}

// adviseProjects names the shared caches there are, each with a command
// bound to the folder it names: a tool's own setting may point elsewhere.
func (r spaceReport) adviseProjects() {
	ctx, cancel := context.WithDeadline(context.Background(), r.until)
	defer cancel()
	lead := "  You can clear these build caches while no build is running.\n  They fill up again:\n"
	for _, c := range sharedCaches {
		dir := filepath.Join(cacheVolume, c.dir)
		if used := cacheUse(ctx, dir); used != "" {
			fmt.Fprintf(r.w, "%s    %s  %s\n      %s=%s %s\n", lead, dir, used, c.env, dir, c.clear)
			lead = ""
		}
	}
	fmt.Fprintln(r.w, "  Other files in /workspace belong to your projects.")
	fmt.Fprintln(r.w, "  Don't delete them to make room.")
	r.adviseGrowth("--workspace")
}

func (r spaceReport) adviseGrowth(flag string) {
	fmt.Fprintf(r.w, "  To grow it, on the host: pairtask size plan %s GIB,\n", flag)
	fmt.Fprintln(r.w, "  then pairtask size apply. Applying can end running agent sessions.")
}

// cacheUse is what the cache in dir holds, for people: a lower bound, or
// unknown, once time ran out, so a cache that is there is always named. ""
// for one that isn't, or is empty.
func cacheUse(ctx context.Context, dir string) string {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}
	used := dirSize(ctx, dir)
	switch {
	case ctx.Err() == nil && used == 0:
		return ""
	case ctx.Err() == nil:
		return size(used)
	case used == 0:
		return "size unknown"
	}
	return "at least " + size(used)
}
