package hub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/spaceowner"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

// #781. Record the request body and destination, never the authorization header.
type outboxTransport struct {
	answer mapRefreshResponse
	sent   []outboxRequest
}
type outboxRequest struct {
	method, url string
	body        []byte
}

func (d *outboxTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, err
	}
	d.sent = append(d.sent, outboxRequest{req.Method, req.URL.String(), body})
	return d.answer.RoundTrip(req)
}

type queuedSpaceOp struct {
	retryFixture
	dir      *outboxTransport
	invite   store.SpaceInvite
	link     space.Invite
	deadline time.Time
}

func submitThroughProxy(t *testing.T, kind string, reply mapRefreshResponse) queuedSpaceOp {
	t.Helper()
	f := queuedSpaceOp{retryFixture: newRetryFixture(t), dir: &outboxTransport{answer: reply}}
	f.h.SetSpaces(SpaceConfig{HTTP: &http.Client{Transport: f.dir}})
	req := protocol.SpaceRequest{Op: protocol.SpaceOpMapSubmit, Space: f.m.Space}
	var record any
	now := time.Now()
	if kind == "change" || kind == "invite" {
		messageWorkerOK(t, f.h.store.PinSpace(context.Background(), f.pin))
		messageWorkerOK(t, f.h.KeepSpaceMap(context.Background(), f.m.Space, f.m))
	}
	switch kind {
	case "map":
		req.Op, req.Directory = protocol.SpaceOpMapPublish, f.pin.Base
		record = mapPut{Put: space.MapPut{Map: f.m}}
	case "invite":
		req.Op = protocol.SpaceOpMapInvite
		inv, err := f.me.Invite(spaceowner.Current{Map: f.m, Mark: f.m.Mark()}, [32]byte{1}, now, time.Hour)
		messageWorkerOK(t, err)
		f.invite = store.SpaceInvite{Space: f.m.Space, Owner: f.pin.Owner, TokenHash: hex.EncodeToString(inv.TokenHash[:])}
		record = inv
	case "change":
		record = f.me.Change(spaceowner.Request{Action: pairbook.ChangeUnbind, Space: f.m.Space, Base: f.m.Mark(), Workspace: pairbook.KeyID(f.binding.WorkspaceKey)}, now)
	case "join":
		f.link = space.Invite{Space: f.m.Space, Owner: f.pin.Owner, Base: f.pin.Base, Token: [32]byte{7}}
		f.deadline = now.Add(time.Hour)
		req.Link, req.Until = f.link.String(), f.deadline
		record = f.me.Change(spaceowner.Request{Action: pairbook.ChangeJoin, Space: f.m.Space, Base: f.m.Mark(), Name: "Member", Binding: f.binding, TokenHash: sha256.Sum256(f.link.Token[:])}, now)
	default:
		t.Fatal("unknown operation", kind)
	}
	err := runMapOp(t, f.h, req, record)
	if err == nil || !strings.Contains(err.Error(), strconv.Itoa(reply.status)) {
		t.Fatalf("%s: expected visible HTTP %d failure, got %v", kind, reply.status, err)
	}
	messageSyncEqual(t, len(f.dir.sent), 1)
	return f
}

func (f queuedSpaceOp) queue(t *testing.T, want int) []store.SpaceSend {
	t.Helper()
	rows, err := f.h.store.SpaceSends(context.Background())
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(rows), want)
	return rows
}

func (f queuedSpaceOp) checkInvite(t *testing.T, want store.InviteState) {
	t.Helper()
	state, err := f.h.store.SpaceInviteFor(context.Background(), f.invite, "pending", time.Now())
	messageWorkerOK(t, err)
	messageSyncEqual(t, state, want)
}

func TestProxyOutboxRetriesSameRequestOncePerPass(t *testing.T) {
	for _, kind := range []string{"map", "invite", "change", "join"} {
		t.Run(kind, func(t *testing.T) {
			f := submitThroughProxy(t, kind, mapRefreshResponse{403, "<html>Proxy denied</html>"})
			first := f.queue(t, 1)[0]
			if kind == "join" {
				encoded := base64.RawURLEncoding.EncodeToString(f.link.Token[:])
				if !bytes.Equal(first.Token, f.link.Token[:]) || !first.ExpiresAt.Equal(f.deadline) || !bytes.Contains(f.dir.sent[0].body, []byte(encoded)) {
					t.Fatal("join token or original expiry lost")
				}
			}
			if kind == "invite" {
				f.checkInvite(t, store.InviteLive)
			}
			for i, reply := range []mapRefreshResponse{
				{401, "portal"}, {407, ""}, {451, `{"error":"forbidden"}`},
				{403, `{"error":"blocked"}`}, {403, `{"error":"forbidden","via":"proxy"}`}, {503, ""},
			} {
				f.dir.answer = reply
				f.h.resendOutbox(context.Background())
				messageSyncEqual(t, len(f.dir.sent), i+2)
				if !reflect.DeepEqual(f.queue(t, 1)[0], first) {
					t.Fatalf("HTTP %d changed the queued record", reply.status)
				}
			}
			f.dir.answer = mapRefreshResponse{204, ""}
			before := len(f.dir.sent)
			f.h.resendOutbox(context.Background())
			f.queue(t, 0)
			if kind == "invite" {
				f.checkInvite(t, store.InviteLive)
			}
			f.h.resendOutbox(context.Background())
			messageSyncEqual(t, len(f.dir.sent), before+1)
			for _, sent := range f.dir.sent[1:] {
				if !reflect.DeepEqual(sent, f.dir.sent[0]) {
					t.Fatal("retry changed method, destination or body")
				}
			}
		})
	}
}

func TestProxyOutboxFinalAnswersSettleInvite(t *testing.T) {
	for _, reply := range []mapRefreshResponse{
		{401, `{"error":"unauthorized"}`}, {403, `{"error":"forbidden"}`}, {404, ""}, {405, ""},
	} {
		t.Run(strconv.Itoa(reply.status), func(t *testing.T) {
			f := submitThroughProxy(t, "invite", reply)
			f.queue(t, 0)
			f.checkInvite(t, store.InviteUnknown)
			f.h.resendOutbox(context.Background())
			messageSyncEqual(t, len(f.dir.sent), 1)
		})
	}
}

func TestProxyOutboxJoinStopsAtExpiryOrNewPin(t *testing.T) {
	for _, reason := range []string{"expired", "moved"} {
		t.Run(reason, func(t *testing.T) {
			f := submitThroughProxy(t, "join", mapRefreshResponse{403, ""})
			f.queue(t, 1)
			ctx := context.Background()
			if reason == "expired" {
				f.h.SetSpaceTiming(SpaceTiming{Now: func() time.Time { return f.deadline }, After: realSpaceTiming().After})
			} else {
				messageWorkerOK(t, f.h.unpinSpace(ctx, spaceKey(f.pin.Space)))
				pin := f.pin
				pin.Base = "https://replacement.example"
				messageWorkerOK(t, f.h.store.PinSpace(ctx, pin))
			}
			f.dir.answer = mapRefreshResponse{204, ""}
			f.h.resendOutbox(ctx)
			f.queue(t, 0)
			messageSyncEqual(t, len(f.dir.sent), 1)
		})
	}
}
