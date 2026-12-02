package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// read_status says when an active declaration may be stale (#481).
func TestStatusAnswerSaysWhenItMayBeStale(t *testing.T) {
	h := newTestHub(t)
	st := &protocol.AgentStatus{AgentID: "a", SessionID: "s", State: "active", DeclaredAt: time.Now().Add(-3 * time.Hour)}
	h.present(map[string]*Client{}, st)
	if !st.Stale {
		t.Fatal("a 3-hour-old active declaration isn't marked stale")
	}
	st.DeclaredAt = time.Now()
	h.present(map[string]*Client{}, st)
	if st.Stale {
		t.Fatal("a fresh declaration is marked stale")
	}
}
