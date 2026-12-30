package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// An agent session writes into its home as it starts: settings, session
// files, the shell prompt's cache. When the home volume is full that write
// fails somewhere unrelated (#371), so start checks the space first and
// says what fills it and what is safe to clear.

const (
	// capacityRefuse is the free space below which start refuses: too
	// little for a session to write its first files.
	capacityRefuse = 64 << 20
	// capacityWarn is the free space below which any disk is low; a larger
	// one is low sooner (lowSpace). start then warns and goes on.
	capacityWarn = 256 << 20
	// cacheSizing bounds how long a report measures the caches it names.
	cacheSizing = 2 * time.Second
)

// homeSpace is how full the agent's home is.
type homeSpace struct {
	Path        string
	Free, Total uint64
}

// capacityFunc reports the agent home's space; nil skips the check.
type capacityFunc func() (homeSpace, error)

// homeCapacity is the space left on the file system holding home.
func homeCapacity() (homeSpace, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return homeSpace{}, err
	}
	var st unix.Statfs_t
	if err := unix.Statfs(home, &st); err != nil {
		return homeSpace{}, err
	}
	bsize := uint64(st.Bsize) // a block size is never negative
	return homeSpace{Path: home, Free: st.Bavail * bsize, Total: st.Blocks * bsize}, nil
}

// disposableCaches are the build caches under home that are safe to clear,
// each with the command that clears it.
type cacheDir struct{ dir, clear string }

var disposableCaches = []cacheDir{
	{".cache/go-build", "go clean -cache"},
	{"go/pkg/mod", "go clean -modcache"},
	{".npm", "npm cache clean --force"},
	{".cache/pip", "pip cache purge"},
	{".cache/uv", "uv cache clean"},
	{".cache/starship", "rm -rf ~/.cache/starship"},
}

// cacheVolume is where the build caches live once the image moves them off
// the home (#400): the projects volume. Copies left in home are then old
// and only deleted.
var cacheVolume = "/workspace/.cache"

// checkCapacity refuses to start when home has too little space left and
// warns when it or another disk runs low; a check that can't run doesn't
// stop the start.
func checkCapacity(rt startRuntime) int {
	r := newSpaceReport(rt.Stderr, "pairtask start")
	r.disks(rt.Disks, homeDir())
	if r.home(rt.Capacity) {
		return 1
	}
	return 0
}

// spaceReport writes one command's warnings about space: where, as whom,
// and until when it may measure caches, all of its disks together.
type spaceReport struct {
	w     io.Writer
	who   string
	until time.Time
}

func newSpaceReport(w io.Writer, who string) spaceReport {
	return spaceReport{w, who, time.Now().Add(cacheSizing)}
}

// homeDir is the agent's home, or "" when it isn't known.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// runHomeCheck is `pairtask home-check`, run as an agent's shell starts:
// the same report as start's, which never fails the shell.
func runHomeCheck(stderr io.Writer) int {
	r := newSpaceReport(stderr, "pairtask")
	r.disks(statDisk, homeDir())
	r.home(homeCapacity)
	return 0
}

// home writes what's wrong when the agent's home is low on space, and
// reports whether it's too low to start a session.
func (r spaceReport) home(capacity capacityFunc) bool {
	if capacity == nil {
		return false
	}
	space, err := capacity()
	if err != nil || !lowSpace(space.Free, space.Total) {
		return false
	}
	full := space.Free < capacityRefuse
	lead := r.who + ": warning: the agent home is nearly full"
	if full {
		lead = r.who + ": the agent home is full, so an agent session can't start"
	}
	fmt.Fprintf(r.w, "%s: %s free of %s in %s.\n", lead, size(space.Free), size(space.Total), space.Path)
	r.adviseHome(space.Path)
	return full
}

// adviseHome names the caches that hold space and how to clear each, then
// how to grow the volume. Nothing is deleted here.
func (r spaceReport) adviseHome(home string) {
	w := r.w
	ctx, cancel := context.WithDeadline(context.Background(), r.until)
	defer cancel()
	moved := cacheMoved()
	if moved {
		fmt.Fprintln(w, "  Build caches now live in "+cacheVolume+", on the projects volume; old copies in the home are safe to delete:")
	} else {
		fmt.Fprintln(w, "  Build caches are safe to clear; they refill as needed:")
	}
	for _, c := range disposableCaches {
		if used := cacheUse(ctx, filepath.Join(home, c.dir)); used != "" {
			fmt.Fprintf(w, "    ~/%s  %s  →  %s\n", c.dir, used, c.clearCommand(moved))
		}
	}
	fmt.Fprintln(w, "  Keep ~/.codex, ~/.claude, ~/.pi and ~/.local/state: they hold the agents' settings and sessions.")
	fmt.Fprintln(w, "  To grow the volume, set agent_home_gib in the sandbox settings on the host, then pairtask plan and pairtask apply.")
}

// clearCommand clears a home cache: with the tool while the tool uses it,
// else by removing the old copy, which the tool no longer reads.
func (c cacheDir) clearCommand(moved bool) string {
	if moved {
		return "rm -rf ~/" + c.dir
	}
	return c.clear
}

// cacheMoved: the image keeps the caches on the projects volume.
func cacheMoved() bool {
	info, err := os.Stat(cacheVolume)
	return err == nil && info.IsDir()
}

// dirSize is the bytes of regular files under dir, as far as ctx allows;
// 0 when it doesn't exist.
func dirSize(ctx context.Context, dir string) uint64 {
	var total uint64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return fs.SkipAll
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
			total += uint64(info.Size()) // a file size is never negative
		}
		return nil
	})
	return total
}

// size is n bytes for people: MiB below a GiB, else GiB with one decimal.
func size(n uint64) string {
	if n < 1<<30 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
}
