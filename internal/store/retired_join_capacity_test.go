package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

func TestRetiredJoinKeepsHistoryWithoutTakingOpenCapacity(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	for i := range peer.MaxOpenJoins {
		joinStart(t, f.db, fmt.Sprintf("join-%d", i))
	}
	// The existing durable retirement marker is the deciding fact, even
	// if a historical join retained its old awaiting_acceptance state.
	_, err := f.raw.Exec("UPDATE peer_joins SET state='awaiting_acceptance', retired_at=? WHERE operation_id='join-0'", time.Now().UTC().Format(time.RFC3339Nano))
	pairOK(t, err)
	joinStart(t, f.db, "next")
	rows, err := f.db.Joins(ctx)
	pairOK(t, err)
	pairEqual(t, len(rows), peer.MaxOpenJoins+1)
	old, found, err := f.db.GetJoin(ctx, "join-0")
	pairOK(t, err)
	pairEqual(t, found, true)
	pairEqual(t, old.RetiredAt.IsZero(), false)
	pairEqual(t, old.State, peer.JoinAwaitingAcceptance)
}
