package store_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestStatsRecoversLegacyPairedRecipientFromLocalCopy(t *testing.T) {
	f := namespaceFixture(t)
	f.wireImported(t, "known-recipient", "first fixture message", 1)
	second := namespaceMessage("unknown-recipient", "second fixture message")
	second.N = 2
	namespaceAccept(t, f, second)
	withoutRecipient, err := f.db.ImportRemote(context.Background(), namespacePending(t, f, second.ID), 2, messageAt)
	pairOK(t, err)
	pairEqual(t, withoutRecipient.State, store.ImportImported)

	// A genuine operator-only DM has no agent recipient or import to recover.
	operatorDM := namespaceMessage("operator-dm", "fixture message to the owner")
	operatorDM.N, operatorDM.To = 3, nil
	namespaceAccept(t, f, operatorDM)

	// Some old rows lost agent recipients from paired history. Keep one
	// local copy with a recipient and one with no remaining route evidence.
	_, err = f.raw.Exec(`UPDATE peer_messages SET to_agents = NULL WHERE contact = ? AND direction = 'in'`, f.key)
	pairOK(t, err)
	_, err = f.raw.Exec(`UPDATE remote_imports SET recipients = 'null' WHERE contact = ?`, f.key)
	pairOK(t, err)
	_, err = f.raw.Exec(`UPDATE messages SET recipient = '' WHERE seq = ?`, withoutRecipient.Msg.Seq)
	pairOK(t, err)

	stats := statsNow(t, f.db, messageAt.Add(time.Hour))
	pairEqual(t, stats.Accepted, 3)
	pairEqual(t, stats.RoutesTotal, 2)
	want := []protocol.StatsParty{
		{Kind: protocol.PartyAgent, ID: "recipient"},
		{Kind: protocol.PartyOperator},
	}
	for _, to := range want {
		if !slices.ContainsFunc(stats.Routes, func(route protocol.StatsRoute) bool {
			return route.From.Contact == f.key && route.From.ID == "remote-sender" &&
				route.To == to && route.Messages == 1
		}) {
			t.Errorf("missing route to %+v in %+v", to, stats.Routes)
		}
	}
}

func TestStatsAgentDestinationsCountOnePairedFanoutAndExcludeOperatorAndIncoming(t *testing.T) {
	f := namespaceFixture(t)
	ctx := context.Background()

	// A single send names two agents. Both routes exist, while the paired
	// workspace gets one count for this send and one for the following DM.
	_, err := f.db.PeerMessages().Queue(ctx, messaging.Outgoing{
		Contact: f.key, ID: "remote-fanout", Text: "fixture to two agents",
		Now: messageAt, From: "sender", To: []string{"target-a", "target-b"},
	})
	pairOK(t, err)
	_, err = f.db.PeerMessages().Queue(ctx, messaging.Outgoing{
		Contact: f.key, ID: "remote-person", Text: "fixture to paired operator",
		Now: messageAt, From: "sender",
	})
	pairOK(t, err)
	_, err = f.db.PeerMessages().Queue(ctx, messaging.Outgoing{
		Contact: f.key, ID: "operator-send", Text: "fixture from local operator",
		Now: messageAt, To: []string{"target-a"},
	})
	pairOK(t, err)
	f.wireImported(t, "incoming", "fixture from remote agent", 1)
	refusedSend(t, f, refusedPost(f, "remote-room", "engineering"))
	statsLocal(t, f.db, statsSend{"to-local-owner", "sender", "operator", "", messageAt, nil})
	statsLocal(t, f.db, statsSend{"to-square", "sender", protocol.Broadcast, "", messageAt, nil})
	statsLocal(t, f.db, statsSend{"local-agent", "sender", "recipient", "", messageAt, []string{"recipient"}})
	statsLocal(t, f.db, statsSend{"notice", protocol.SystemSenderID, "recipient", "", messageAt, nil})

	stats := statsNow(t, f.db, messageAt.Add(time.Hour))
	pairEqual(t, stats.Accepted, 8)
	pairEqual(t, stats.RoutesTotal, 9)
	counts, total := wireDestinations(t, stats)
	want := map[string]int{
		"workspace/" + f.key + "/":       2,
		"room/" + f.key + "/engineering": 1,
		"workspace//":                    1,
		"operator//":                     1,
		"everyone//":                     1,
	}
	pairEqual(t, total, len(want))
	if !maps.Equal(counts, want) {
		t.Fatalf("destinations = %v, want %v", counts, want)
	}
	for _, to := range []string{"target-a", "target-b"} {
		if !slices.ContainsFunc(stats.Routes, func(route protocol.StatsRoute) bool {
			return route.From.ID == "sender" && route.To.Contact == f.key && route.To.ID == to && route.Messages == 1
		}) {
			t.Errorf("missing route to %s in %+v", to, stats.Routes)
		}
	}
}

// wireDestinations are the destinations as a client reads them, each once,
// by kind/contact/ID, and how many there are in all.
func wireDestinations(t *testing.T, stats protocol.Stats) (map[string]int, int) {
	t.Helper()
	counts := map[string]int{}
	raw, err := json.Marshal(stats)
	pairOK(t, err)
	var wire struct {
		Destinations []struct {
			To       protocol.StatsParty `json:"to"`
			Messages int                 `json:"messages"`
		} `json:"destinations"`
		DestinationsTotal int `json:"destinations_total"`
	}
	pairOK(t, json.Unmarshal(raw, &wire))
	for _, destination := range wire.Destinations {
		to := destination.To
		key := to.Kind + "/" + to.Contact + "/" + to.ID
		if _, exists := counts[key]; exists {
			t.Fatalf("duplicate destination %q", key)
		}
		counts[key] = destination.Messages
	}
	return counts, wire.DestinationsTotal
}
