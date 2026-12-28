//go:build linux

package server

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestAgentRoomMentionRefusesAnUnavailableTaggedInbox(t *testing.T) {
	f := roomFixture(t)
	sender, _ := roomPeer(f, "alpha-one", protocol.Version)
	tagged, _ := roomPeer(f, "alpha-two", protocol.Version)
	observer, _ := roomPeer(f, "observer", protocol.Version, "alpha")

	_, err := f.db.Exec(`WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x < ?)
INSERT INTO durable_messages(message_id,wire_bytes,storage_bytes) SELECT 'tag-quota-'||x,1,1 FROM n`, store.MaxPendingMessages)
	operatorNoError(t, err)
	_, err = f.db.Exec(`INSERT INTO durable_inbox(message_id,agent_id,session_id)
SELECT message_id,'alpha-two','' FROM durable_messages WHERE message_id LIKE 'tag-quota-%'`)
	operatorNoError(t, err)

	msg := roomScope("attention-with-full-inbox", "alpha")
	msg["mentions"] = []string{"alpha-two"}
	out := roomSend(sender, msg)
	operatorEqual(t, "no accepted post silently loses its tag", out.text("type"), protocol.TypeError)
	operatorEqual(t, "capacity refusal identifies the tagged agent", strings.Contains(out.text("detail"), "alpha-two"), true)
	operatorEqual(t, "no partial room post is persisted", f.count("messages"), 0)

	roomRecipients(t, roomSend(sender, roomScope("untagged-at-capacity", "alpha")), "observer", protocol.OperatorID)
	operatorEqual(t, "ordinary posts still reach healthy room members", observer.frame().text("message_id"), "untagged-at-capacity")

	_, err = f.db.Exec(`DELETE FROM durable_inbox WHERE message_id = 'tag-quota-1' AND agent_id = 'alpha-two'`)
	operatorNoError(t, err)
	roomRecipients(t, roomSend(sender, msg), "alpha-two", "observer", protocol.OperatorID)
	requireMentions(t, tagged.frame(), "alpha-two")
}
