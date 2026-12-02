package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// PageAfter is the oldest messages above a cursor, newest first as every
// page, with more saying newer ones follow (#425): one page whatever the
// backlog below the cursor.
func TestPeerMessagesAcceptancePageAfterReadsForwardFromACursor(t *testing.T) {
	db, contact := messageFixture(t)
	s := db.PeerMessages()
	ctx := context.Background()
	for i := 1; i <= 5; i++ {
		_, err := s.Accept(ctx, contact, messageWire(fmt.Sprintf("in-%d", i), uint64(i)), messageAt)
		pairOK(t, err)
	}
	all := messagePage(t, s, contact) // newest first
	cursors := func(rows []messaging.Row) (ids []string) {
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return ids
	}
	page, more, err := s.PageAfter(ctx, contact, 0, 2)
	pairOK(t, err)
	pairEqual(t, fmt.Sprint(cursors(page)), "[in-2 in-1]")
	pairEqual(t, more, true)
	page, more, err = s.PageAfter(ctx, contact, all[2].Cursor, 10) // above in-3
	pairOK(t, err)
	pairEqual(t, fmt.Sprint(cursors(page)), "[in-5 in-4]")
	pairEqual(t, more, false)
	page, _, err = s.CurrentPageAfter(ctx, contact, all[0].Cursor, 10)
	pairOK(t, err)
	pairEqual(t, len(page), 0)
}
