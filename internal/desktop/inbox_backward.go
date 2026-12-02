package desktop

import (
	"cmp"
	"context"
	"slices"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The safe backward scan, for a broker that doesn't page forward (#425):
// the history is paged newest first, back until a page reaches the cursor
// or the history ends, however long that is, so nothing above the cursor
// is ever skipped.

// back walks the history with contact back from the newest. Each page is
// older than the one before, so the walk ends.
func (w *newerWalk) back(ctx context.Context, n *Node, contact string) error {
	w.rows, w.newest = nil, nil
	before := int64(0)
	for {
		page, err := n.contactPage(ctx, contact, before)
		if err != nil {
			return err
		}
		reached := w.takeBack(page)
		next, older := olderThan(page, before)
		if w.finishedBack(reached, older) {
			return nil
		}
		before = next
	}
}

// finishedBack: the page reached the cursor, the history ended, or one
// message was all that was asked about.
func (w *newerWalk) finishedBack(reached, older bool) bool {
	if reached || !older {
		return true
	}
	return w.first && len(w.rows) > 0
}

// takeBack keeps page's wanted messages above the cursor, the oldest keep
// of all seen, and says whether the page reached the cursor.
func (w *newerWalk) takeBack(page *protocol.ContactMessagePage) bool {
	if w.newest == nil {
		w.newest = page
	}
	reached := false
	for _, m := range page.Messages {
		reached = reached || m.Cursor <= w.after
		if m.Cursor > w.after && w.sel.wants(m) {
			w.rows = append(w.rows, m)
		}
	}
	slices.SortFunc(w.rows, func(a, b protocol.ContactMessageView) int { return cmp.Compare(a.Cursor, b.Cursor) })
	w.rows = w.rows[:min(len(w.rows), w.keep)]
	return reached
}
