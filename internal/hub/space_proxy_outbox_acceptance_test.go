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

// queuedOps build each kind of request and the record it queues.
var queuedOps = map[string]func(*testing.T, *queuedSpaceOp) (protocol.SpaceRequest, any){
	"map": func(_ *testing.T, f *queuedSpaceOp) (protocol.SpaceRequest, any) {
		return protocol.SpaceRequest{Op: protocol.SpaceOpMapPublish, Space: f.m.Space, Directory: f.pin.Base}, mapPut{Put: space.MapPut{Map: f.m}}
	},
	"invite": func(t *testing.T, f *queuedSpaceOp) (protocol.SpaceRequest, any) {
		f.keepMap(t)
		inv, err := f.me.Invite(spaceowner.Current{Map: f.m, Mark: f.m.Mark()}, [32]byte{1}, time.Now(), time.Hour)
		messageWorkerOK(t, err)
		f.invite = store.SpaceInvite{Space: f.m.Space, Owner: f.pin.Owner, TokenHash: hex.EncodeToString(inv.TokenHash[:])}
		return protocol.SpaceRequest{Op: protocol.SpaceOpMapInvite, Space: f.m.Space}, inv
	},
	"change": func(t *testing.T, f *queuedSpaceOp) (protocol.SpaceRequest, any) {
		f.keepMap(t)
		return protocol.SpaceRequest{Op: protocol.SpaceOpMapSubmit, Space: f.m.Space},
			f.me.Change(spaceowner.Request{Action: pairbook.ChangeUnbind, Space: f.m.Space, Base: f.m.Mark(), Workspace: pairbook.KeyID(f.binding.WorkspaceKey)}, time.Now())
	},
	"join": func(_ *testing.T, f *queuedSpaceOp) (protocol.SpaceRequest, any) {
		now := time.Now()
		f.link = space.Invite{Space: f.m.Space, Owner: f.pin.Owner, Base: f.pin.Base, Token: [32]byte{7}}
		f.deadline = now.Add(time.Hour)
		return protocol.SpaceRequest{Op: protocol.SpaceOpMapSubmit, Space: f.m.Space, Link: f.link.String(), Until: f.deadline},
			f.me.Change(spaceowner.Request{Action: pairbook.ChangeJoin, Space: f.m.Space, Base: f.m.Mark(), Name: "Member", Binding: f.binding, TokenHash: sha256.Sum256(f.link.Token[:])}, now)
	},
}

// keepMap makes this workspace a member of the space already.
func (f *queuedSpaceOp) keepMap(t *testing.T) {
	t.Helper()
	messageWorkerOK(t, f.h.store.PinSpace(context.Background(), f.pin))
	messageWorkerOK(t, f.h.KeepSpaceMap(context.Background(), f.m.Space, f.m))
}

func submitThroughProxy(t *testing.T, kind string, reply mapRefreshResponse) queuedSpaceOp {
	t.Helper()
	f := queuedSpaceOp{retryFixture: newRetryFixture(t), dir: &outboxTransport{answer: reply}}
	f.h.SetSpaces(SpaceConfig{HTTP: &http.Client{Transport: f.dir}})
	req, record := queuedOps[kind](t, &f)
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

// checkJoin: a join waits with its secret and the invite's own expiry.
func (f queuedSpaceOp) checkJoin(t *testing.T, first store.SpaceSend) {
	t.Helper()
	messageSyncEqual(t, bytes.Equal(first.Token, f.link.Token[:]), true)
	messageSyncEqual(t, first.ExpiresAt.Equal(f.deadline), true)
	encoded := base64.RawURLEncoding.EncodeToString(f.link.Token[:])
	messageSyncEqual(t, bytes.Contains(f.dir.sent[0].body, []byte(encoded)), true)
}

// staysQueued: every answer that isn't the directory's own leaves the
// record as it was, after one send per pass.
func (f queuedSpaceOp) staysQueued(t *testing.T, first store.SpaceSend) {
	t.Helper()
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
}

// settles: the directory takes the record once, and nothing is sent after.
func (f queuedSpaceOp) settles(t *testing.T) {
	t.Helper()
	f.dir.answer = mapRefreshResponse{204, ""}
	before := len(f.dir.sent)
	f.h.resendOutbox(context.Background())
	f.queue(t, 0)
	f.h.resendOutbox(context.Background())
	messageSyncEqual(t, len(f.dir.sent), before+1)
	for _, sent := range f.dir.sent[1:] {
		if !reflect.DeepEqual(sent, f.dir.sent[0]) {
			t.Fatal("retry changed method, destination or body")
		}
	}
}

func TestProxyOutboxRetriesSameRequestOncePerPass(t *testing.T) {
	none := func(*testing.T, queuedSpaceOp, store.SpaceSend) {}
	live := func(t *testing.T, f queuedSpaceOp, _ store.SpaceSend) { f.checkInvite(t, store.InviteLive) }
	for _, tc := range []struct {
		kind          string
		queued, taken func(*testing.T, queuedSpaceOp, store.SpaceSend)
	}{
		{"map", none, none},
		{"invite", live, live},
		{"change", none, none},
		{"join", func(t *testing.T, f queuedSpaceOp, first store.SpaceSend) { f.checkJoin(t, first) }, none},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := submitThroughProxy(t, tc.kind, mapRefreshResponse{403, "<html>Proxy denied</html>"})
			first := f.queue(t, 1)[0]
			tc.queued(t, f, first)
			f.staysQueued(t, first)
			f.settles(t)
			tc.taken(t, f, first)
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
