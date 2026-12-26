//go:build linux

package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestOperatorStatsRangesChangeTrafficAndPreserveCurrentInbox(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	database := filepath.Join(t.TempDir(), "stats.db")
	ages := []time.Duration{31 * 24 * time.Hour, 8 * 24 * time.Hour, 25 * time.Hour, time.Hour}
	seedStatsRangeMessages(t, database, now, ages)
	owner := sessionOpen(newOperatorFixture(t, os.Getuid(), database))

	for _, tc := range []struct {
		name  string
		days  int
		count int
	}{
		{name: "default remains one day", count: 1},
		{name: "one day", days: 1, count: 1},
		{name: "one week", days: 7, count: 2},
		{name: "thirty days", days: 30, count: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"message_id": fmt.Sprintf("stats-days-%d", tc.days)}
			days := tc.days
			if days > 0 {
				fields["stats_request"] = map[string]int{"days": days}
			} else {
				days = 1
			}
			response, _ := owner.request(protocol.TypeOperatorStats, fields)
			operatorEqual(t, "stats response", response.text("type"), protocol.TypeOperatorStatsResult)
			stats := sessionDecode[desktopStatsWire](t, response, "stats")
			operatorEqual(t, "window duration", stats.Until.Sub(stats.Since), time.Duration(days)*24*time.Hour)
			operatorEqual(t, "accepted within range", stats.Accepted, tc.count)
			operatorEqual(t, "receipt within range for a send outside it", statsAgentCount(t, stats.Stats, "reader").Received, 1)
			operatorEqual(t, "sent within range", statsAgentCount(t, stats.Stats, "writer").Sent, tc.count)
			operatorEqual(t, "distinct routes", stats.RoutesTotal, 1)
			operatorEqual(t, "listed routes", len(stats.Routes), 1)
			operatorEqual(t, "route count", stats.Routes[0].Messages, tc.count)
			operatorEqual(t, "inboxes now", len(stats.Inboxes), 1)
			inbox := stats.Inboxes[0]
			operatorEqual(t, "waiting includes sends outside range", inbox.Pending, len(ages))
			operatorEqual(t, "oldest is original send time", inbox.OldestAt != nil && inbox.OldestAt.Equal(now.Add(-ages[0])), true)
			operatorEqual(t, "reported days", stats.Days, days)
		})
	}
}

type desktopStatsWire struct {
	protocol.Stats
	Days         int `json:"days"`
	Destinations []struct {
		To       protocol.StatsParty `json:"to"`
		Messages int                 `json:"messages"`
	} `json:"destinations"`
	DestinationsTotal int `json:"destinations_total"`
}

func TestOperatorStatsRejectsUnsupportedRangesAndRouteLimits(t *testing.T) {
	owner := sessionOpen(newOperatorFixture(t, os.Getuid(), ""))
	for _, option := range []struct {
		field string
		value int
	}{
		{field: "days", value: -1},
		{field: "days", value: 2},
		{field: "days", value: 31},
		{field: "routes", value: -1},
		{field: "routes", value: 201},
	} {
		t.Run(fmt.Sprintf("%s_%d", option.field, option.value), func(t *testing.T) {
			response, _ := owner.request(protocol.TypeOperatorStats, map[string]any{
				"message_id":    "invalid-stats-option",
				"stats_request": map[string]int{option.field: option.value},
			})
			operatorEqual(t, "validation error", response.text("code"), protocol.ErrMalformedFrame)
			operatorEqual(t, "no stats body", len(response["stats"]), 0)
		})
	}
}

func TestOperatorStatsRouteLimitDoesNotCapDestinationCounts(t *testing.T) {
	const total = 21
	database := filepath.Join(t.TempDir(), "stats.db")
	db, err := store.Open(database)
	operatorNoError(t, err)
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Minute)
	for i := range total {
		recipient := fmt.Sprintf("reader-%02d", i)
		operatorNoError(t, db.PersistMessage(ctx, protocol.Message{
			Type: protocol.TypeMsg, Seq: uint64(i + 1), TS: &at,
			MessageID: fmt.Sprintf("route-%02d", i), From: "writer", To: recipient,
			Origin: protocol.OriginAgent, Payload: []byte(`{"text":"fixture message"}`),
		}, "fixture-writer", nil))
	}
	operatorNoError(t, db.Close())
	owner := sessionOpen(newOperatorFixture(t, os.Getuid(), database))

	legacy := readOperatorStats(t, owner)
	operatorEqual(t, "legacy route length", len(legacy.Routes), 10)
	operatorEqual(t, "legacy route total", legacy.RoutesTotal, total)

	response, _ := owner.request(protocol.TypeOperatorStats, map[string]any{
		"message_id":    "stats-desktop-route-limit",
		"stats_request": map[string]int{"routes": 20},
	})
	operatorEqual(t, "stats response", response.text("type"), protocol.TypeOperatorStatsResult)
	stats := sessionDecode[desktopStatsWire](t, response, "stats")
	operatorEqual(t, "route length", len(stats.Routes), 20)
	operatorEqual(t, "route total", stats.RoutesTotal, total)
	operatorEqual(t, "message total", stats.Accepted, total)
	operatorEqual(t, "destinations total", stats.DestinationsTotal, 1)
	operatorEqual(t, "one local destination", len(stats.Destinations), 1)
	destination := stats.Destinations[0]
	operatorEqual(t, "local agents destination", destination.To.Kind, "workspace")
	operatorEqual(t, "destination is local", destination.To.Contact, "")
	operatorEqual(t, "destination includes unlisted routes", destination.Messages, total)
}

func seedStatsRangeMessages(t *testing.T, database string, now time.Time, ages []time.Duration) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(database)
	operatorNoError(t, err)
	defer db.Close()
	reader := protocol.Recipient{AgentID: "reader", SessionID: "fixture-reader"}
	_, err = db.ClaimPendingFor(ctx, reader, protocol.Version)
	operatorNoError(t, err)
	for i, age := range ages {
		at := now.Add(-age)
		id := fmt.Sprintf("range-message-%d", i)
		msg := protocol.Message{
			Type: protocol.TypeMsg, Seq: uint64(i + 1), TS: &at,
			MessageID: id, From: "writer", To: reader.AgentID,
			Origin: protocol.OriginAgent, Durable: true, AckRequested: true,
			Payload: []byte(`{"text":"fixture message"}`),
		}
		operatorNoError(t, db.PersistMessage(ctx, msg, "fixture-writer", []protocol.Recipient{reader}))
	}
	_, err = db.Acknowledge(ctx, store.Acknowledgment{
		MessageID: "range-message-0", Recipient: reader, Stage: protocol.StageAdapterReceived,
		ProtocolVersion: protocol.Version,
	})
	operatorNoError(t, err)
}

func statsAgentCount(t *testing.T, stats protocol.Stats, agentID string) protocol.StatsAgent {
	t.Helper()
	index := slices.IndexFunc(stats.Agents, func(agent protocol.StatsAgent) bool { return agent.AgentID == agentID })
	if index < 0 {
		t.Fatalf("missing agent %q from stats: %+v", agentID, stats.Agents)
	}
	return stats.Agents[index]
}
