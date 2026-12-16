package chat_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAgentsReviewFooterOnlineOnce(t *testing.T) {
	h := agentStatusHarness(t, agentStatusDeclaration("active"))
	v2Command(h, "/agents")
	for _, w := range []int{48, 60, 75, 76, 120, 200} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			h.input(tea.WindowSizeMsg{Width: w, Height: 30})
			rows := strings.Split(ansi.Strip(h.m.View().Content), "\n")
			footer := strings.TrimSpace(rows[len(rows)-1])
			if strings.Count(footer, "1 on") != 1 {
				t.Errorf("want one online count in %q", footer)
			}
		})
	}
}

func TestAgentsReviewWaitingCountMatches(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 160, Height: 36})
	alice := agentStatusDeclaration("waiting")
	alice.WaitingOn = "operator"
	old := alice
	old.AgentID, old.SessionID, old.Connected = "old", "old-session", false
	old.DeclaredAt = time.Now().Add(-4 * time.Hour)
	h.reply(h.take(protocol.TypeOperatorSnapshot), agentStatusSnapshot(1, alice, old))
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/agents")
	view := ansi.Strip(h.m.View().Content)
	v3Contains(t, view, "1 not seen")
	if strings.Contains(view, "WAITING ON YOU (2)") && strings.Contains(view, "1 waiting on you") {
		t.Error("panel shows 2 waiting, footer shows 1")
	}
}
