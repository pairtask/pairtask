package store

import (
	"context"

	"github.com/pairtask/pairtask/internal/protocol"
)

// remoteReadersIndex finds a post's readers without the contact, which leads
// the table's own key.
const remoteReadersIndex = `
CREATE INDEX IF NOT EXISTS peer_agent_acks_message ON peer_agent_acks(message_id, read_at, contact, agent);
`

// remoteReaders are the paired workspaces' agents that acknowledged a post
// to a room here, in the order this side heard of it. Only a workspace
// still paired counts, in its current pairing.
func remoteReaders(ctx context.Context, q rowsQuerier, messageID string) ([]protocol.RemoteReader, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.agent, a.contact, a.pairing_epoch FROM peer_agent_acks a
JOIN peer_contacts c ON c.identity_key = a.contact AND c.pairing_epoch = a.pairing_epoch AND c.unpaired_at = ''
JOIN message_metadata mm ON mm.message_id = a.message_id AND COALESCE(mm.room, '') != ''
WHERE a.message_id = ? ORDER BY a.read_at, a.contact, a.agent LIMIT ?`, messageID, protocol.RemoteReaders)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.RemoteReader
	for rows.Next() {
		var r protocol.RemoteReader
		if err := rows.Scan(&r.AgentID, &r.Workspace, &r.PairingEpoch); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
