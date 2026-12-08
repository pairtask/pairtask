//go:build linux

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/hub"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// The real chat transport must negotiate the capability from the real
// broker; stubbing it in the model hides regressions in session_open.
func TestChatSpaceTabsRealSessionNegotiatesAndReadsPinnedSpace(t *testing.T) {
	book := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer book.Close()
	f := newConfiguredRedeemOperator(t, redeemConfig(), "", func(h *hub.Hub) { h.SetSpaces(hub.SpaceConfig{HTTP: book.Client()}) })
	const id = "0123456789abcdef0123456789abcdef"
	ep, err := f.h.PairingEndpoint()
	operatorNoError(t, err)
	operatorNoError(t, f.st.PinSpace(context.Background(), space.Pin{Space: id, Owner: ep.Identity.Fingerprint(), Base: book.URL, JoinedAt: time.Now()}))
	// Wait for the isolated socket to start listening, without registering.
	probe := operatorDial(t, f.operator)
	probe.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tr, info, err := chat.SocketDialer(f.operator, 3*time.Second)(ctx)
	operatorNoError(t, err)
	defer tr.Close()
	if !info.HasCapability(protocol.CapabilitySpaceTabs) {
		t.Fatalf("real chat transport did not negotiate space_tabs; capabilities=%v", info.Capabilities)
	}
	request, err := tr.Request(protocol.Message{Type: protocol.TypeOperatorSpace, SpaceRequest: &protocol.SpaceRequest{Op: protocol.SpaceOpMapStatus}})
	operatorNoError(t, err)
	result := awaitSpaceResult(ctx, t, tr, request)
	if len(result.Pins) != 1 || result.Pins[0].Space != id {
		t.Fatalf("pinned space missing from map_status: %+v", result)
	}
}

// awaitSpaceResult is the answer to request, skipping other frames.
func awaitSpaceResult(ctx context.Context, t *testing.T, tr chat.Transport, request string) *protocol.SpaceResult {
	t.Helper()
	for {
		frame := nextFrame(ctx, t, tr)
		if frame.RequestID != request {
			continue
		}
		if frame.Type != protocol.TypeOperatorSpaceResult || frame.SpaceResult == nil {
			t.Fatalf("map_status failed: %s %s", frame.Code, frame.Detail)
		}
		return frame.SpaceResult
	}
}

// nextFrame is the transport's next frame, failing on a timeout or close.
func nextFrame(ctx context.Context, t *testing.T, tr chat.Transport) protocol.Message {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatal("map_status response timed out")
	case frame, ok := <-tr.Incoming():
		if !ok {
			t.Fatal("transport closed")
		}
		return frame
	}
	return protocol.Message{}
}
