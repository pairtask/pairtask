//go:build linux

package server

import (
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

func TestEveryoneAssignedReplyPreservesPerson(t *testing.T) {
	f := pairedMentionsServer(t)
	home := f.peer("home-a", protocol.Version)
	req := pairedMentionsRequest(f.key, "shared-root", "home-a")
	req["contact_to"] = []string{"remote-a"}
	req["contact_operator"] = true
	pairedMentionsSend(t, f, req)
	notice, _ := pairedMentionsNotice(t, home, f.key, pairedMentionsAudience{Operator: true, Agents: []string{"remote-a"}})
	pairedMentionsReplyResult(t, home, "shared-answer", notice.MessageID)
	rows := pairedMentionsRows(t, f)
	operatorEqual(t, "root and reply", len(rows), 2)
	for _, row := range rows {
		operatorEqual(t, "person on "+row.ID, row.Operator, true)
		operatorEqual(t, "agents on "+row.ID, len(row.To), 1)
		operatorEqual(t, "agent on "+row.ID, row.To[0], "remote-a")
	}
}
