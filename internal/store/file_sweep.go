package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A sweep removes what the files directory holds that no row keeps any
// more: an outbox snapshot of an offer withdrawn, denied or ended, and a
// partial or inbox file of an offer no longer fetched or kept (#640).
// Expiry of standing offers is the rows'; this catches the rest. A file
// changed within sweepGrace is left, so nothing just started is taken.

// sweepGrace is how long a file the rows don't name yet is left alone.
const sweepGrace = 10 * time.Minute

// sweepFiles removes what no row keeps from the three directories.
func (p *PeerMessages) sweepFiles(ctx context.Context, now time.Time) error {
	if p.files == "" {
		return nil
	}
	return errors.Join(
		p.sweepDir(ctx, sweep{dir: outboxDir, now: now, kept: keptSnapshots}),
		p.sweepDir(ctx, sweep{dir: partialDir, now: now, kept: keptReceived}),
		p.sweepDir(ctx, sweep{dir: inboxDir, now: now, kept: keptReceived}),
	)
}

// sweep is one directory's sweep: kept names the files its rows keep.
type sweep struct {
	dir  string
	now  time.Time
	kept func(context.Context, fileTx) (map[string]bool, error)
}

// sweepDir lists the directory first, then reads what the rows keep, so a
// file whose row is new is either named or within the grace.
func (p *PeerMessages) sweepDir(ctx context.Context, s sweep) error {
	dir := filepath.Join(p.files, s.dir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	kept, err := s.kept(ctx, p.db)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if kept[e.Name()] || !s.stale(e) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// stale: a regular file unchanged for longer than the grace.
func (s sweep) stale(e os.DirEntry) bool {
	info, err := e.Info()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return s.now.Sub(info.ModTime()) > sweepGrace
}

// keptSnapshots are the outbox names of offers standing or waiting.
func keptSnapshots(ctx context.Context, q fileTx) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT offer_id FROM file_offers_out WHERE state IN ('offered', 'pending_approval')`)
	if err != nil {
		return nil, err
	}
	ids, err := scanStrings(rows)
	return setOf(ids, func(id string) string { return id }), err
}

// keptReceived are the receiving names of files fetched, held or kept,
// in their contact's current pairing.
func keptReceived(ctx context.Context, q fileTx) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT contact || ' ' || offer_id FROM file_offers_in
WHERE state IN ('fetching', 'awaiting_approval', 'verified') AND pairing_epoch = `+currentEpochFor("file_offers_in.contact"))
	if err != nil {
		return nil, err
	}
	pairs, err := scanStrings(rows)
	return setOf(pairs, func(pair string) string {
		contact, offer, _ := strings.Cut(pair, " ")
		return receivedName(contact, offer)
	}), err
}

func setOf(items []string, name func(string) string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[name(it)] = true
	}
	return out
}
