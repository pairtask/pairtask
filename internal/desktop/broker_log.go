package desktop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// The broker's own log (home Mac, 2026-12-04): whoever launches the owner,
// the app, Claude Desktop or the login agent, its log also goes to a file in
// the data directory, so nothing is lost when stderr goes nowhere. Only the
// owner, which holds the database lock, writes it; it is rotated by size.

const (
	brokerLogName = "broker.log"
	brokerLogMax  = 5 << 20 // bytes per file
	brokerLogKeep = 3       // older files: broker.log.1 … .3
)

// rotatingFile appends to path and rotates it past brokerLogMax.
type rotatingFile struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

// openRotating opens the broker log in dir's logs folder.
func openRotating(dir string) (*rotatingFile, error) {
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return nil, err
	}
	r := &rotatingFile{path: filepath.Join(logs, brokerLogName)}
	return r, r.open()
}

func (r *rotatingFile) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	size, err := private(f)
	if err != nil {
		f.Close()
		return err
	}
	r.f, r.size = f, size
	return nil
}

// private makes sure f is a regular file only its owner reads, whatever
// mode an older file had, and answers its size.
func private(f *os.File) (int64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("%s isn't a regular file", f.Name())
	}
	if info.Mode().Perm() != 0o600 {
		if err := f.Chmod(0o600); err != nil {
			return 0, err
		}
	}
	return info.Size(), nil
}

func (r *rotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return 0, os.ErrClosed
	}
	if r.size > 0 && r.size+int64(len(p)) > brokerLogMax {
		if err := r.rotate(); err != nil {
			return 0, err // nothing appended past the cap
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate shifts broker.log.N up by one, dropping the oldest, and starts an
// empty broker.log. When the live file can't move, nothing more is written
// to it: the write fails, and the next one tries again.
func (r *rotatingFile) rotate() error {
	if err := r.f.Close(); err != nil {
		return err
	}
	r.f = nil
	for i := brokerLogKeep - 1; i >= 1; i-- {
		_ = r.shift(i) // a missing older file is the usual case
	}
	if err := r.shift(0); err != nil {
		return errors.Join(err, r.open())
	}
	return r.open()
}

// shift moves the file numbered i (0: the live one) to i+1.
func (r *rotatingFile) shift(i int) error {
	return os.Rename(r.numbered(i), r.numbered(i+1))
}

func (r *rotatingFile) numbered(i int) string {
	if i == 0 {
		return r.path
	}
	return fmt.Sprintf("%s.%d", r.path, i)
}

// Close closes the file; a nil one, never opened, closes as nothing.
func (r *rotatingFile) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}

// teeHandler hands each record to both handlers.
type teeHandler struct{ a, b slog.Handler }

func (t teeHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return t.a.Enabled(ctx, l) || t.b.Enabled(ctx, l)
}

func (t teeHandler) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range []slog.Handler{t.a, t.b} {
		if h.Enabled(ctx, r.Level) {
			errs = append(errs, h.Handle(ctx, r.Clone()))
		}
	}
	return errors.Join(errs...)
}

func (t teeHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return teeHandler{t.a.WithAttrs(attrs), t.b.WithAttrs(attrs)}
}

func (t teeHandler) WithGroup(name string) slog.Handler {
	return teeHandler{t.a.WithGroup(name), t.b.WithGroup(name)}
}

// brokerLog is log also written to dir's logs/broker.log, and the file to
// close when the owner stops; when the file can't be opened, log alone.
func brokerLog(log *slog.Logger, dir string) (*slog.Logger, *rotatingFile) {
	f, err := openRotating(dir)
	if err != nil {
		log.Warn("the broker's log file can't be written; logging to stderr only", "error", err)
		return log, nil
	}
	file := slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelInfo})
	return slog.New(teeHandler{log.Handler(), file}), f
}
