package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

// routeListDirectory publishes addresses for every node.
type routeListDirectory struct {
	space.MapDirectory
	addresses []string
}

func (d routeListDirectory) MapAddress(context.Context, space.Pin, ed25519.PublicKey) (pairbook.SignedAddress, error) {
	return pairbook.SignedAddress{Address: pairbook.Address{Addrs: d.addresses}}, nil
}

// #531 end to end (fixture by codex-1): the responder unpairs, the peer
// only serves and never dials, and the space publishes the peer's routes.
// The notice reaches it at the first route that answers, within one
// attempt, and the peer persists the unpair.
func TestNoticeSpaceRouteAcceptanceDeliversToAPeerThatNeverDials(t *testing.T) {
	const live = "127.0.0.1:8002"
	const stale = "127.0.0.1:8003"
	for _, tc := range []struct {
		name      string
		addresses []string
		stall     bool
	}{
		{name: "one published route", addresses: []string{live}},
		{name: "first published route unreachable", addresses: []string{stale, live}},
		{name: "first published route times out", addresses: []string{stale, live}, stall: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			low, high := newDialOrderPair(t)
			local, remote := high.dialer.h, low.dialer.h
			localKey, remoteKey := high.dialer.id.Fingerprint(), low.dialer.id.Fingerprint()
			req := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{1}}
			messageWorkerOK(t, high.responder.accept(ctx, remoteKey, req))
			messageWorkerOK(t, low.dialer.install(ctx, req, "127.0.0.1:8001"))
			requireMatchingPairing(t, req, low, high)
			local.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
				return routeListDirectory{addresses: tc.addresses}, nil
			}})
			type observed struct {
				result messaging.ControlResult
				err    error
			}
			result := make(chan observed, 1)
			var dialed []string
			local.SetPairing(PairingConfig{Dial: func(dialContext context.Context, address string) (net.Conn, error) {
				dialed = append(dialed, address)
				if address != live {
					if tc.stall {
						<-dialContext.Done()
						return nil, dialContext.Err()
					}
					return nil, errors.New("fixture endpoint unavailable")
				}
				client, server := net.Pipe()
				go func() {
					defer server.Close()
					conn, err := firstcontact.ServerWith(ctx, server, low.dialer.id, time.Now, firstcontact.ServerOptions{ControlPins: remote.controlPins})
					if err != nil {
						result <- observed{err: err}
						return
					}
					defer conn.Close()
					admitted, err := remote.admitControl(ctx, localKey)
					if err != nil {
						result <- observed{err: err}
						return
					}
					run, err := (messaging.ControlSession{Frames: conn.MessageFrames(ctx), Store: admitted, Contact: localKey}).Serve(ctx)
					result <- observed{result: run, err: err}
				}()
				return client, nil
			}})
			c, ok, err := local.store.Contact(ctx, remoteKey)
			messageWorkerOK(t, err)
			if !ok || c.Destination != "" {
				t.Fatalf("responder does not start with an address: %+v", c)
			}
			const operation = "route-unpair"
			now := time.Now()
			audit, err := local.store.RecordOperatorAudit(ctx, store.OperatorAudit{
				Action: "contact unpair", MessageID: operation, Scope: remoteKey, Result: store.AuditPending,
			})
			messageWorkerOK(t, err)
			_, _, err = local.store.UnpairContact(ctx, store.ContactUnpair{
				OperationID: operation, Contact: remoteKey, Confirm: remoteKey, SeenEpoch: 1, AuditID: audit, At: now,
			})
			messageWorkerOK(t, err)
			due, err := local.store.PeerMessages().PendingNotices(ctx, now)
			messageWorkerOK(t, err)
			if len(due) != 1 {
				t.Fatalf("queued notices: %+v", due)
			}
			if tc.stall {
				attemptContext, finish := context.WithTimeout(ctx, 2*time.Second)
				local.deliverNotice(attemptContext, due[0])
				finish()
			} else {
				local.deliverNotice(ctx, due[0])
			}
			if !slices.Equal(dialed, tc.addresses) {
				t.Fatalf("dialed %v, want %v", dialed, tc.addresses)
			}
			select {
			case got := <-result:
				messageWorkerOK(t, got.err)
				if !got.result.Received || !got.result.ClosedByUnpair {
					t.Fatalf("remote did not persist the unpair: %+v", got.result)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			pending, err := local.store.PeerMessages().PendingNotices(ctx, time.Now())
			messageWorkerOK(t, err)
			if len(pending) != 0 {
				t.Fatalf("unpair stayed pending: %+v", pending)
			}
			attempt, err := local.store.PeerMessages().Notice(ctx, remoteKey, due[0].Gen)
			messageWorkerOK(t, err)
			if attempt.Attempts != 1 {
				t.Fatalf("notice attempts: got %d, want 1", attempt.Attempts)
			}
		})
	}
}

// A space's route is used only while its current map grants the pair: a
// revoked grant gives no route and asks the directory nothing.
func TestNoticeSpaceRouteAcceptanceRequiresACurrentGrant(t *testing.T) {
	ctx := context.Background()
	low, high := newDialOrderPair(t)
	local := high.dialer.h
	peerKey := low.dialer.id.Fingerprint()
	req := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{1}}
	messageWorkerOK(t, high.responder.accept(ctx, peerKey, req))
	local.SetPairing(PairingConfig{Dial: func(context.Context, string) (net.Conn, error) {
		return nil, net.ErrClosed
	}})
	lookups := 0
	local.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		lookups++
		return routeListDirectory{addresses: []string{"127.0.0.1:8002"}}, nil
	}})
	if _, _, ok := local.noticeContact(ctx, peerKey); !ok {
		t.Fatal("the current grant did not resolve the route")
	}
	old, _, _, err := local.store.SpaceMap(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	next := old.SpaceMap
	next.Version++
	next.Grants = nil
	owner := hubSpaceKey("retire owner")
	messageWorkerOK(t, local.KeepSpaceMap(ctx, hubSpaceID, pairbook.SignSpaceMap(owner, next)))
	if _, _, ok := local.noticeContact(ctx, peerKey); ok {
		t.Fatal("the revoked grant still resolved a route")
	}
	if lookups != 1 {
		t.Fatalf("revoked grant performed a directory lookup: %d total", lookups)
	}
}
