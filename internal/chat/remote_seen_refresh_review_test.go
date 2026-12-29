package chat

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRemoteSeenFollowsNewerSnapshot(t *testing.T) {
	old := protocol.RemoteReader{AgentID: "previous-reader", Workspace: homeKey}
	replacement := protocol.RemoteReader{AgentID: "current-reader", Workspace: homeKey}
	for _, tc := range []struct {
		name string
		next []protocol.RemoteReader
	}{
		{name: "unpaired"},
		{name: "replacement", next: []protocol.RemoteReader{replacement}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New(Options{})
			m.epoch = "epoch"
			e := &entry{direction: "sent", msg: protocol.Message{MessageID: "post", Room: "docs"}}
			m.timeline.upsert(e)
			snapshot := func(rev uint64, readers []protocol.RemoteReader) {
				m.revision = rev
				m.statusRefreshed(pendingRequest{}, protocol.Message{
					Type: protocol.TypeOperatorSnapshot,
					Snapshot: &protocol.OperatorSnapshot{
						Watermark:  protocol.Watermark{Epoch: m.epoch, Revision: rev},
						RecentSent: []protocol.SentSummary{{MessageID: "post", RemoteSeen: readers}},
					},
				})
			}
			snapshot(1, []protocol.RemoteReader{old})
			snapshot(2, tc.next)
			if !slices.Equal(e.remoteSeen, tc.next) {
				t.Fatalf("newer snapshot retained readers %v, want %v", e.remoteSeen, tc.next)
			}
			m.applyHistoryStages(e, protocol.HistoryEntry{
				Direction: "sent", RemoteSeen: []protocol.RemoteReader{old},
			}, protocol.Watermark{Epoch: m.epoch, Revision: 1})
			if !slices.Equal(e.remoteSeen, tc.next) {
				t.Fatalf("old history restored a previous reader: %v", e.remoteSeen)
			}
		})
	}
}
