package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/store"
)

func TestSpaceAgentReachNeverInheritsRetiredDirectory(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	f.installedEpoch(t, 101)
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(ctx, f.contact, []string{"old-agent"}, messageAt))
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{Connected: true, DirectoryKnown: true, Agents: []string{"old-agent"}})
	endPairing(t, f, unpairRequest(t, f, "reach-retire"))
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{})
	next := f.epochOutcome(t, 102)
	_, err := f.db.Commit(ctx, next)
	pairOK(t, err)
	result := f.deliverEpoch(t, next)
	pairEqual(t, result.Epoch, int64(2))
	pairEqual(t, epochCount(t, f.raw, `SELECT count(*) FROM peer_directory WHERE pairing_epoch=1`), 1)
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{Connected: true})
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(ctx, f.contact, nil, messageAt))
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{Connected: true, DirectoryKnown: true})
}

func TestSpaceAgentReachDoesNotOfferPausedOrPeerEndedContact(t *testing.T) {
	f := pairedFixture(t)
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(context.Background(), f.contact, []string{"shared"}, messageAt))
	setPaused(t, f, "reach-pause", true)
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{})
	setPaused(t, f, "reach-resume", false)
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{Connected: true, DirectoryKnown: true, Agents: []string{"shared"}})
	_, err := f.raw.Exec(`UPDATE peer_contacts SET peer_state='paused' WHERE identity_key=?`, f.contact)
	pairOK(t, err)
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{})
	_, err = f.raw.Exec(`UPDATE peer_contacts SET peer_state='unpaired' WHERE identity_key=?`, f.contact)
	pairOK(t, err)
	assertAgentSnapshot(t, f, store.AgentReachSnapshot{})
}

func assertAgentSnapshot(t *testing.T, f *operatorContactFixture, want store.AgentReachSnapshot) {
	t.Helper()
	snapshots, err := f.db.SpaceAgentReach(context.Background(), []string{f.contact})
	pairOK(t, err)
	got := snapshots[f.contact]
	pairEqual(t, got.Connected, want.Connected)
	pairEqual(t, got.DirectoryKnown, want.DirectoryKnown)
	if !slices.Equal(got.Agents, want.Agents) {
		t.Fatalf("agents = %v, want %v", got.Agents, want.Agents)
	}
}
