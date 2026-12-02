package desktop

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// When this Mac starts refusing a workspace's messages because its inbox
// from it is full (#511), check_inbox says so: on the conversation, and
// at the top, so a polling client can't miss it. Not before an actual
// refusal: a full inbox nobody sent more to holds nothing.

// refuseOne offers one more message, past the bound, and checks it was
// refused.
func (f *incrementalFixture) refuseOne(t *testing.T) {
	t.Helper()
	n := messaging.UnreadMessages + 1
	answer, err := f.node.own.st.PeerMessages().Accept(context.Background(), f.contact,
		messaging.Message{ID: fmt.Sprintf("in-%d", n), N: uint64(n), CreatedAt: f.at, Text: "incoming"}, f.at)
	incrementalOK(t, err)
	desktopSpaceCheck(t, answer.Refusal.Reason == messaging.ReasonInboxFull, "not refused for a full inbox: %+v", answer)
}

func checkInbox(t *testing.T, f *incrementalFixture) InboxResult {
	t.Helper()
	convs, err := f.node.inbox(context.Background(), InboxArgs{From: f.contact, Consumer: "reader"})
	incrementalOK(t, err)
	return inboxResult(convs)
}

func TestCheckInboxNamesAWorkspaceItRefusesOnlyOnceItRefused(t *testing.T) {
	quickReads(t)
	f := newIncrementalFixture(t)
	for i := 1; i <= messaging.UnreadMessages; i++ {
		f.incoming(t, i)
	}
	out := checkInbox(t, f)
	desktopSpaceCheck(t, out.Warning == "", "warned before any refusal: %q", out.Warning)
	desktopSpaceCheck(t, out.HeldFrom == nil, "held_from before any refusal: %v", out.HeldFrom)
	desktopSpaceCheck(t, out.Conversations[0].HeldFrom == nil, "conversation held before any refusal")
	f.refuseOne(t)
	out = checkInbox(t, f)
	desktopSpaceCheck(t, slices.Equal(out.HeldFrom, []string{f.contact}), "held_from: %v", out.HeldFrom)
	desktopSpaceCheck(t, strings.HasPrefix(out.Warning, "Inbox full: new messages from Inbox Contact are refused"), "warning: %q", out.Warning)
	h := out.Conversations[0].HeldFrom
	if h == nil {
		t.Fatal("the conversation doesn't say it is held")
	}
	desktopSpaceCheck(t, h.Refused == 1, "refused %d, want 1", h.Refused)
	desktopSpaceCheck(t, h.Since.Equal(f.at), "since %v, want the first refusal's %v", h.Since, f.at)
}
