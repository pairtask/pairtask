//go:build linux

package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestApprovedAgentOfferReachesPeer(t *testing.T) {
	sides := newInstantPair(t).sides()
	sender, receiver := sides[0], sides[1]
	agent, err := bridge.Dial(t.Context(), bridge.ClientConfig{SocketPath: sender.f.agent, AgentID: "worker", Harness: "test"})
	operatorNoError(t, err)
	t.Cleanup(agent.Close)
	sender.shareRemoteAgents(t, "worker")
	path := filepath.Join(t.TempDir(), "notes.txt")
	operatorNoError(t, os.WriteFile(path, []byte("notes"), 0600))
	result, err := agent.OfferFile(t.Context(), bridge.OfferFileRequest{Workspace: sender.key, Path: path})
	operatorNoError(t, err)
	operatorEqual(t, "one pending offer", len(result.Offered), 1)
	offer := result.Offered[0]
	operatorEqual(t, "approval required", offer.State, "pending_approval")
	reply := sender.f.send(protocol.Message{Type: protocol.TypeOperatorFiles, RequestID: "approve",
		FilesRequest: &protocol.FilesRequest{Op: protocol.FilesApprove, OfferID: offer.OfferID}})
	operatorEqual(t, "approval", reply.Type, protocol.TypeOperatorFilesResult)
	sent := sender.awaitRemoteView(t, func(v protocol.ContactMessageView) bool {
		return v.ID == offer.MessageID && (v.State == "delivered" || v.State == "refused")
	})
	if sent.State == "refused" {
		t.Fatalf("peer refused agent offer: %s %s", sent.RefusalClass, sent.RefusalReason)
	}
	got := receiver.awaitRemoteView(t, func(v protocol.ContactMessageView) bool { return v.ID == offer.MessageID })
	operatorEqual(t, "author", got.From, "worker")
	operatorEqual(t, "one signed offer", len(got.Offers), 1)
	operatorEqual(t, "offer ID", got.Offers[0].ID, offer.OfferID)
	if got.Seal == "" {
		t.Fatal("missing agent seal")
	}
}
