package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// An active declaration not renewed for over two hours may no longer hold
// (#481): the conversation's status line says so; a fresh one doesn't, and
// neither does an old idle or done one.
func TestAgentStatusChatAcceptanceMarksAnOldActiveDeclaration(t *testing.T) {
	old := agentStatusDeclaration("active")
	old.DeclaredAt = time.Now().Add(-5 * time.Hour)
	h := agentStatusHarness(t, old)
	conversationOpen(h, "alice")
	v3Contains(t, ansi.Strip(h.m.View().Content), "may be stale")

	fresh := agentStatusHarness(t, agentStatusDeclaration("active"))
	conversationOpen(fresh, "alice")
	if strings.Contains(ansi.Strip(fresh.m.View().Content), "may be stale") {
		t.Fatal("a 12-minute-old declaration is marked stale")
	}
}

func TestAgentStatusMayBeStaleOnlyForWorkInProgress(t *testing.T) {
	now := time.Now()
	for state, want := range map[string]bool{"active": true, "waiting": true, "blocked": false, "idle": false, "done": false} {
		st := protocol.AgentStatus{State: state, DeclaredAt: now.Add(-3 * time.Hour)}
		if got := st.MayBeStale(now); got != want {
			t.Errorf("%s declared 3h ago: stale %v", state, got)
		}
	}
	if (protocol.AgentStatus{State: "active", DeclaredAt: now.Add(-time.Hour)}).MayBeStale(now) {
		t.Error("an hour-old active declaration is stale")
	}
}
