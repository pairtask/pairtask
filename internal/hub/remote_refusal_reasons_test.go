package hub

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// peerAt has key's last session agree on version v.
func peerAt(t *testing.T, h *Hub, key string, v byte) {
	t.Helper()
	session, err := h.store.PeerMessages().Admit(t.Context(), key)
	messageWorkerOK(t, err)
	messageWorkerOK(t, session.SawVersion(t.Context(), v))
}

func refusedSaying(t *testing.T, got protocol.Message, code, words string) {
	t.Helper()
	messageSyncEqual(t, got.Code, code)
	if !strings.Contains(got.Detail, words) {
		t.Fatalf("the refusal says %q, want it to say %q", got.Detail, words)
	}
}

// A workspace on an older pairtask takes messages and no review requests.
// The agent hears that it is the version, not "reply not queued".
func TestReviewRequestToAnOlderWorkspaceSaysItNeedsAnUpdate(t *testing.T) {
	h, key := remoteHubFixture(t)
	a := remoteHubClient(t, h, "sender", 14)
	remoteHubShare(t, h, key, a.ID)
	peerAt(t, h, key, messaging.ReviewBindVersion-1)

	refusedSaying(t, workspaceRouteResult(t, h, a, remoteReviewMessage(key)), protocol.ErrRecipientUnavailable, "it needs an update")
	messageSyncEqual(t, workspaceRouteResult(t, h, a, workspaceMessage(key, "plain")).Stage, protocol.StageAccepted)
}

// One request too many names the limit and where to see the open ones.
func TestReviewRequestPastTheLimitSaysSo(t *testing.T) {
	h, key := remoteHubFixture(t)
	a := remoteHubClient(t, h, "sender", 14)
	remoteHubShare(t, h, key, a.ID)
	ask := func(n int) protocol.Message {
		m := remoteReviewMessage(key)
		m.MessageID = fmt.Sprintf("ask-%d", n)
		return workspaceRouteResult(t, h, a, m)
	}
	for n := range store.AsksOutPerRequester {
		messageSyncEqual(t, ask(n).Stage, protocol.StageAccepted)
	}
	got := ask(store.AsksOutPerRequester)
	refusedSaying(t, got, protocol.ErrInboxFull, "at most 16 from one agent to one workspace")
	refusedSaying(t, got, protocol.ErrInboxFull, "reviews_asked")
}

func TestOnlyAnUnknownCauseIsInternal(t *testing.T) {
	for err, code := range map[error]string{
		store.ErrAsksFull:                            protocol.ErrInboxFull,
		store.ErrPeerTooOld:                          protocol.ErrRecipientUnavailable,
		store.ErrNotSigned:                           protocol.ErrUnsignedRefused,
		fmt.Errorf("queue: %w", store.ErrPeerTooOld): protocol.ErrRecipientUnavailable,
		errors.New("disk is full"):                   protocol.ErrInternal,
	} {
		messageSyncEqual(t, remoteReplyError(err).code, code)
	}
}
