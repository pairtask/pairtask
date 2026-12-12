package store

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

// LapsedSpaceMap is space's kept map as it verified within its own
// validity: the space's last word on whom it grants, out of date only
// because no newer one could be fetched (#607). found is false when none
// is kept, or the directory refused this workspace (a suspension), which
// is an answer and not an outage.
func (s *Store) LapsedSpaceMap(ctx context.Context, space string) (v pairbook.VerifiedMap, found bool, err error) {
	suspended, err := s.SpaceMapSuspended(ctx, space)
	if err != nil || suspended {
		return v, false, err
	}
	pin, pinned, err := spacePin(ctx, s.db, space)
	if err != nil || !pinned {
		return v, false, err
	}
	m, mark, kept, err := s.SpaceMap(ctx, space)
	if err != nil || !kept {
		return v, false, err
	}
	v, err = m.Verify(space, pin.Owner, mark, time.UnixMilli(m.SpaceMap.ExpiresAt-1))
	return v, err == nil, err
}
