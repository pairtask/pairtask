package bridge

import (
	"context"
	"testing"
)

func TestEagerStartNeverConsumesARealToolConnectionGap(t *testing.T) {
	path, stop := startBroker(t)
	ctx := context.Background()
	c, err := NewRedialingClient(ClientConfig{SocketPath: path, AgentID: "desktop-check", Harness: "test"})
	requireNoError(t, err)
	t.Cleanup(c.Close)
	// A real tool won the gate before the scheduled startup goroutine.
	_, err = c.Receive(ctx, 20, 0)
	requireNoError(t, err)
	old := c.client
	stop()
	waitForClientSignal(t, old.done, "established disconnect not observed")
	// The startup goroutine finally runs. Its result is not shown to the
	// model; it must not acknowledge or consume the established gap.
	_ = c.Announce(ctx)
	assertEqual(t, "startup cannot mark a tool-visible gap as shown", c.gapShown, false)
	c.dial = func(context.Context) (*Client, error) {
		t.Fatal("first real tool silently redialed after an established gap")
		return nil, nil
	}
	assertErrorContains(t, c.Send(ctx, "peer", "check"), "broker connection closed")
	assertEqual(t, "first real tool surfaces the gap", c.gapShown, true)
}

func TestEagerStartPreservesAnExistingOwnerAndRetriesAfterRelease(t *testing.T) {
	path, _ := startBroker(t)
	owner := connectAgent(t, path, "desktop-check")
	peer := connectAgent(t, path, "peer")
	c, err := NewRedialingClient(ClientConfig{SocketPath: path, AgentID: "desktop-check", Harness: "test"})
	requireNoError(t, err)
	t.Cleanup(c.Close)
	assertErrorContains(t, c.Announce(context.Background()), "duplicate_id")
	requireNoError(t, peer.Send(context.Background(), "desktop-check", "owner still here"))
	assertEqual(t, "existing owner gets message", nextFrame(t, owner).From, "peer")
	oldSession := owner.sessionID
	owner.Close()
	out := registerAfterRelease(t, c)
	assertEqual(t, "retry connected", out.Connected, true)
	assertEqual(t, "new session", out.SessionID != oldSession, true)
}
