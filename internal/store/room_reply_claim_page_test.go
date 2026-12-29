package store

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomReplyAdvisoryIncludesHolderBeyondClaimPage(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "room-claims.db"))
	roomClaimsOK(t, err)
	t.Cleanup(func() { _ = s.Close() })
	_, err = s.db.Exec(`INSERT INTO message_metadata(message_id, seq, sender_session, in_reply_to, ack_requested, origin, room)
VALUES ('question', 1, '', '', 0, 'operator', 'engineering');
INSERT INTO peer_contacts(identity_key, name, destination, established_at, joined, invited)
VALUES ('work', 'work', '', '2026-12-29T13:00:00Z', 1, 0), ('office', 'office', '', '2026-12-29T13:00:00Z', 1, 0);`)
	roomClaimsOK(t, err)
	const notice = `INSERT INTO remote_claims(contact, pairing_epoch, message_id, agent, role, task, state, seq, at, received_at, taken)
VALUES (?, 1, 'question', ?, 'owner', ?, 'active', 1, ?, '2026-12-29T13:00:00Z', ?)`
	for i := range protocol.ClaimsPerMessage {
		_, err := s.db.Exec(notice, "work", "worker", fmt.Sprintf("task-%02d", i), "2026-12-29T13:00:00Z", i+1)
		roomClaimsOK(t, err)
	}
	_, err = s.db.Exec(notice, "office", "writer", protocol.TaskReply, "2026-12-29T13:01:00Z", protocol.ClaimsPerMessage+1)
	roomClaimsOK(t, err)
	got, err := s.ReplyHeldBy(context.Background(), "question", "someone-else")
	roomClaimsOK(t, err)
	if want := []string{"writer@office"}; !slices.Equal(got, want) {
		t.Fatalf("reply holder = %q, want %q even when the displayed claim page is full", got, want)
	}
}
