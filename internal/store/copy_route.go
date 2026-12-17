package store

import (
	"context"
	"encoding/base64"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Room copies' routes (#662): a copy of a paired workspace's room post
// reaches an agent here with the author's own seal and the route its
// relay signed, so the agent checks both itself. Both come from what was
// kept when the copy arrived, never from the copy's display fields.

// withCopyRoute gives msg, a delivery of a remote room copy, its author's
// seal and its route; any other message is left as it is.
func withCopyRoute(ctx context.Context, q rowQuerier, msg *protocol.Message) error {
	r := msg.Remote
	if r == nil || r.Room == "" || r.MessageID == "" {
		return nil
	}
	key := messageKey{r.Contact, messaging.DirIn, r.MessageID}
	_, origin, err := currentSeals(ctx, q, key)
	if err != nil || len(origin) == 0 {
		return err
	}
	row, ok, err := messageRow(ctx, q, key)
	if err != nil || !ok {
		return err
	}
	rows := []messaging.Row{row.Row}
	if err := withRooms(ctx, q, rows); err != nil {
		return err
	}
	m := rows[0].Message
	r.Origin = base64.StdEncoding.EncodeToString(origin)
	r.Route = &protocol.RemoteRoute{To: m.To, Assigned: m.Assigned, Operator: m.Operator, Author: m.Author, Person: m.Person}
	return nil
}
