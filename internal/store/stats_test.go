package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func statsNow(t *testing.T, db *store.Store, at time.Time) protocol.Stats {
	t.Helper()
	s, err := db.Stats(context.Background(), at)
	pairOK(t, err)
	return s
}

// routesText is "from>to=n …", a party there as id@label.
func routesText(s protocol.Stats) string {
	name := func(p protocol.StatsParty) string {
		id := p.ID
		switch p.Kind {
		case protocol.PartyRoom:
			id = "#" + id
		case protocol.PartyOperator, protocol.PartyEveryone:
			id = p.Kind
		}
		if p.Contact != "" {
			id += "@" + p.Label
		}
		return id
	}
	var out []string
	for _, r := range s.Routes {
		out = append(out, fmt.Sprintf("%s>%s=%d", name(r.From), name(r.To), r.Messages))
	}
	return strings.Join(out, " ")
}

type statsSend struct {
	id, from, to, room string
	at                 time.Time
	recipients         []string
}

func statsLocal(t *testing.T, db *store.Store, m statsSend) {
	t.Helper()
	ctx := context.Background()
	seq, err := db.LastSeq(ctx)
	pairOK(t, err)
	msg := protocol.Message{Type: protocol.TypeMsg, Seq: seq + 1, TS: &m.at, From: m.from, To: m.to, Room: m.room, MessageID: m.id, Origin: protocol.OriginAgent,
		Payload: []byte(`{"text":"hé"}`), Durable: true, AckRequested: true}
	var to []protocol.Recipient
	for _, r := range m.recipients {
		to = append(to, protocol.Recipient{AgentID: r, SessionID: "session-" + r})
	}
	pairOK(t, db.PersistMessage(ctx, msg, "session-"+m.from, to))
}

func TestStatsCountsRoutesInsideTheWindowOnly(t *testing.T) {
	f := workspaceStore(t)
	now := messageAt.Add(48 * time.Hour)
	statsLocal(t, f.db, statsSend{"old", "sender", "target", "", now.Add(-protocol.StatsWindow - time.Second), []string{"target"}})
	statsLocal(t, f.db, statsSend{"direct-1", "sender", "target", "", now.Add(-time.Hour), []string{"target"}})
	statsLocal(t, f.db, statsSend{"direct-2", "sender", "target", "", now, []string{"target"}})
	statsLocal(t, f.db, statsSend{"notice", protocol.SystemSenderID, "target", "", now, []string{"target"}})
	s := statsNow(t, f.db, now)
	pairEqual(t, routesText(s), "sender>target=2")
	pairEqual(t, s.Accepted, 2)
}

// A message to a paired workspace has rows in both tables and counts once,
// under who and where it was for.
func TestStatsCountsPairedMessagesOnce(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, f.request("to-agent"))
	refusedSend(t, f, refusedPost(f, "to-room", "pairtask-dev"))
	s := statsNow(t, f.db, messageAt.Add(time.Hour))
	pairEqual(t, routesText(s), "sender>#pairtask-dev@Alice=1 sender>target@Alice=1")
	pairEqual(t, s.Accepted, 2)
	pairEqual(t, s.Outbox.Queued, 2)
	pairEqual(t, s.Refused, 0)

	refuseMessage(t, f, "to-room", messaging.ReasonNotMember)
	s = statsNow(t, f.db, messageAt.Add(time.Hour))
	pairEqual(t, s.Refused, 1)
	pairEqual(t, s.Outbox.Queued, 1)
	pairEqual(t, s.Accepted, 2) // the notice of the refusal is no message
}

// A post in a room here goes to the room, once, whoever it is copied to.
func TestStatsCountsARoomPostOnce(t *testing.T) {
	r := newRoomCopyFixture(t, 2)
	r.post(t, "room-post")
	s := statsNow(t, r.db, messageAt)
	pairEqual(t, routesText(s), "sender>#"+copyRoom+"=1")
	pairEqual(t, s.Accepted, 1)
}

func TestStatsInboxes(t *testing.T) {
	f := workspaceStore(t)
	for i := range store.MaxPendingMessages {
		statsLocal(t, f.db, statsSend{fmt.Sprintf("m-%02d", i), "target", "sender", "", messageAt.Add(time.Duration(i) * time.Minute), []string{"sender"}})
	}
	s := statsNow(t, f.db, messageAt.Add(time.Hour))
	pairEqual(t, s.InboxesFull, 1)
	pairEqual(t, s.Inboxes[0].AgentID, "sender")
	pairEqual(t, s.Inboxes[0].Pending, store.MaxPendingMessages)
	pairEqual(t, s.Inboxes[0].OldestAt.Equal(messageAt), true)
}

func destinationsText(s protocol.Stats) string {
	var out []string
	for _, d := range s.Destinations {
		name := d.To.Kind
		if d.To.ID != "" {
			name += ":" + d.To.ID
		}
		if d.To.Contact != "" {
			name += "@" + d.To.Label
		}
		out = append(out, fmt.Sprintf("%s=%d", name, d.Messages))
	}
	return strings.Join(out, " ")
}

// Each message of an agent here counts once per destination, however many
// it names there; the operator's own are left out.
func TestStatsDestinations(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, f.request("to-agent"))
	refusedSend(t, f, refusedPost(f, "to-room", "design"))
	at := messageAt
	statsLocal(t, f.db, statsSend{"here", "sender", "target", "", at, []string{"target"}})
	statsLocal(t, f.db, statsSend{"to-operator", "sender", "operator", "", at, []string{"operator"}})
	statsLocal(t, f.db, statsSend{"from-operator", "operator", "sender", "", at, []string{"sender"}})
	s := statsNow(t, f.db, messageAt.Add(time.Hour))
	pairEqual(t, destinationsText(s), "operator=1 workspace=1 workspace@Alice=1 room:design@Alice=1")
	pairEqual(t, s.DestinationsTotal, 4)
	pairEqual(t, s.Days, 1)
}

func TestStatsRanges(t *testing.T) {
	f := workspaceStore(t)
	now := messageAt.Add(40 * 24 * time.Hour)
	for i, days := range []int{0, 3, 20, 35} {
		statsLocal(t, f.db, statsSend{fmt.Sprintf("d-%d", days), "sender", fmt.Sprintf("target-%d", i), "", now.Add(-time.Duration(days) * 24 * time.Hour), []string{"target"}})
	}
	for days, want := range map[int]int{1: 1, 7: 2, 30: 3} {
		s, err := f.db.StatsFor(context.Background(), protocol.StatsRequest{Days: days, Routes: 2}, now)
		pairOK(t, err)
		pairEqual(t, s.Accepted, want)
		pairEqual(t, s.RoutesTotal, want)
		pairEqual(t, len(s.Routes), min(want, 2))
		pairEqual(t, s.Until.Sub(s.Since), time.Duration(days)*24*time.Hour)
	}
}

// A message written before the range and received in it is counted, and its
// row carries the time it was counted by.
func TestStatsAndTheMessageRowShareOneClock(t *testing.T) {
	db, key := messageFixture(t)
	s, now := db.PeerMessages(), messageAt
	late := messageWire("late", 1)
	late.CreatedAt = now.Add(-3 * 24 * time.Hour)
	ackReceive(t, s, key, late) // stored at messageAt
	pairEqual(t, statsNow(t, db, now.Add(time.Hour)).Accepted, 1)
	rows := messagePage(t, s, key)
	pairEqual(t, len(rows), 1)
	pairEqual(t, rows[0].StoredAt.Equal(now), true)
	pairEqual(t, rows[0].CreatedAt.Equal(late.CreatedAt), true)
}
