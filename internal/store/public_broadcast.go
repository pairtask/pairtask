package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

const broadcastExclusionsSchema = `
CREATE TABLE IF NOT EXISTS broadcast_exclusions (message_id TEXT PRIMARY KEY, agents TEXT NOT NULL);
CREATE TRIGGER IF NOT EXISTS forget_broadcast_exclusions AFTER DELETE ON durable_messages BEGIN
 DELETE FROM broadcast_exclusions WHERE message_id = OLD.message_id;
END;
`

// BroadcastAudience is the frozen outcome returned to the author. Excluded
// agents have no pending copy. Retrying the message repeats this outcome.
type BroadcastAudience struct {
	Recipients []protocol.Recipient
	Excluded   []string
}

// PersistPublicBroadcast admits the operator and each agent with inbox space.
// An unavailable operator inbox or a global limit still refuses the whole post.
func (s *Store) PersistPublicBroadcast(ctx context.Context, msg protocol.Message, candidates []protocol.Recipient) (BroadcastAudience, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BroadcastAudience{}, err
	}
	defer tx.Rollback()
	audience, err := publicAudience(ctx, tx, msg, candidates)
	if err != nil {
		return BroadcastAudience{}, err
	}
	if err := taggedFit(msg.Mentions, audience.Excluded); err != nil {
		return BroadcastAudience{}, err
	}
	missed, err := stageRoomCopies(ctx, tx, roomPost{msg: msg}) // #622
	if err != nil {
		return BroadcastAudience{}, err
	}
	audience.Excluded = append(audience.Excluded, missed...)
	route := routedMessage{msg: msg, senderSession: msg.SessionID, recipients: audience.Recipients, excluded: audience.Excluded}
	if err := persistMessage(ctx, tx, route); err != nil {
		return BroadcastAudience{}, err
	}
	return audience, tx.Commit()
}

// taggedFit refuses a post that tags an agent whose inbox has no room: the
// post would leave out exactly who it asks to look.
func taggedFit(tags, excluded []string) error {
	var full []string
	for _, id := range excluded {
		if slices.Contains(tags, id) {
			full = append(full, "@"+id)
		}
	}
	if len(full) == 0 {
		return nil
	}
	return taggedFullError(strings.Join(full, ", "))
}

// taggedFullError names the tagged agents without room; it is an
// ErrInboxFull.
type taggedFullError string

func (e taggedFullError) Error() string {
	return "no room in the inbox of " + string(e) + ", which this post tags; nothing was sent"
}

func (taggedFullError) Is(target error) bool { return target == ErrInboxFull }

func publicAudience(ctx context.Context, tx *sql.Tx, msg protocol.Message, candidates []protocol.Recipient) (BroadcastAudience, error) {
	wire, err := DurableWireBytes(msg)
	if err != nil {
		return BroadcastAudience{}, err
	}
	var audience BroadcastAudience
	for _, r := range candidates {
		if r.AgentID != protocol.OperatorID {
			fits, err := recipientCapacity(ctx, tx, r.AgentID, wire)
			if err != nil {
				return BroadcastAudience{}, err
			}
			if !fits {
				audience.Excluded = append(audience.Excluded, r.AgentID)
				continue
			}
		}
		audience.Recipients = append(audience.Recipients, r)
	}
	return audience, nil
}

func recordBroadcastExclusions(ctx context.Context, tx *sql.Tx, id string, excluded sql.NullString) error {
	if !excluded.Valid {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO broadcast_exclusions VALUES (?,?)", id, excluded.String)
	return err
}
func (s *Store) loadBroadcastExclusions(ctx context.Context, out *RetrySnapshot) error {
	if out.Message.To != protocol.Broadcast {
		return nil
	}
	var encoded string
	err := s.db.QueryRowContext(ctx, "SELECT agents FROM broadcast_exclusions WHERE message_id=?", out.Message.MessageID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(encoded), &out.Excluded)
}
