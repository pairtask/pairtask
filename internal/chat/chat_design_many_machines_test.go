package chat_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatDesignManyMachinesKeepRoomsAgentsAndSpacesVisible(t *testing.T) {
	h := designManyMachines(t)
	saveDesignNavFrame(t, h, "110-many-machines.ansi")
	left := canvasSidebar(h)
	for _, want := range []string{"pairtask-dev", "codex-1", "Engineering", "more connected", "not connected", "!2"} {
		if !strings.Contains(left, want) {
			t.Errorf("sidebar with 38 machines is missing %q", want)
		}
	}
	v2FrameFits(t, h, 110, 34)
}

func TestChatDesignMachineOverflowOpensGoTo(t *testing.T) {
	h := designManyMachines(t)
	clickDesignNavRow(t, h, "more connected")
	saveDesignNavFrame(t, h, "110-goto-38-machines.ansi")
	v3Contains(t, ansi.Strip(h.m.View().Content), "Go to")
	v2Type(h, "rEnDeR-fArM")
	saveDesignNavFrame(t, h, "110-goto-filtered-38-machines.ansi")
	v3Contains(t, ansi.Strip(h.m.View().Content), "render-farm")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "long-name machine selected by filter", canvasSelectedNavKey(h), bobKey)
}

func TestChatDesignNotConnectedRollupOpensInPlace(t *testing.T) {
	h := designManyMachines(t)
	clickDesignNavRow(t, h, "not connected")
	saveDesignNavFrame(t, h, "110-not-connected.ansi")
	left := canvasSidebar(h)
	v3Contains(t, left, "dave-laptop")
	v3Contains(t, left, "unpaired")
	if !h.m.State().SelectedAll {
		t.Error("opening the rollup changed the conversation")
	}
	v2FrameFits(t, h, 110, 34)
}

func designManyMachines(t *testing.T) *chatHarness {
	t.Helper()
	h := canvasNavChat(t, 110, []string{"claude-1", "codex-1"})
	h.input(tea.WindowSizeMsg{Width: 110, Height: 34})
	active := contactChatRow(bobKey, "bob-sandbox", true)
	active.LocalName = "render-farm-for-overnight-regression-testing"
	active.State = "connected"
	space := spaceContact(carolKey, "carol-mac", true)
	space.State = "connected"
	ended := contactChatRow(daveKey, "dave-laptop", false)
	now := time.Now()
	ended.UnpairedAt, ended.State, ended.UnpairedBy = &now, "unpaired", "you"
	contacts := []protocol.PairingContactView{active, space, ended}
	for i := 1; i <= 35; i++ {
		contacts = append(contacts, syntheticNavMachine(i))
	}
	snapshot := contactChatReply(contacts...)
	snapshot.PairingResult.SelfIdentity, snapshot.PairingResult.SelfName = selfKey, "sandbox"
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), snapshot)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	return h
}

func syntheticNavMachine(i int) protocol.PairingContactView {
	key := fmt.Sprintf("sha256:%064x", 0x3000+i)
	c := contactChatRow(key, fmt.Sprintf("office-mac-%02d", i), true)
	if i <= 32 {
		c.State = "connected"
	}
	if i == 35 {
		c.Acks = &protocol.ContactAckSummary{Unacked: 2}
	}
	return c
}

func clickDesignNavRow(t *testing.T, h *chatHarness, label string) {
	t.Helper()
	row := contactLayoutLine(t, canvasSidebar(h), label)
	h.input(tea.MouseClickMsg{X: 3, Y: row, Button: tea.MouseLeft})
}

func saveDesignNavFrame(t *testing.T, h *chatHarness, name string) {
	t.Helper()
	dir := os.Getenv("PK_CHAT_NAV_CAPTURE_DIR")
	if dir == "" {
		return
	}
	if !filepath.IsAbs(dir) {
		t.Fatal("navigation capture directory must be absolute")
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(h.m.View().Content), 0600); err != nil {
		t.Fatal(err)
	}
}
