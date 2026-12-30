package hub

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

// #780. Only the transport is replaced, so status and body pass through
// the same HTTP response decoder and map refresh as a real directory.
type mapRefreshResponse struct {
	status int
	body   string
}

func (r mapRefreshResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/v1/spaces/"+hubSpaceID+"/label" {
		r = mapRefreshResponse{200, `{"label":"Team"}`}
	}
	return &http.Response{
		Request: req, StatusCode: r.status,
		Header: http.Header{"Content-Type": {"application/json"}},
		Body:   io.NopCloser(strings.NewReader(r.body)),
	}, nil
}

func (f *spaceOutageFixture) refreshHTTP(status int, body string) error {
	c := &http.Client{Transport: mapRefreshResponse{status, body}}
	f.hub.SetSpaces(SpaceConfig{HTTP: c, Clock: f.timing().Now})
	return f.hub.RefreshSpace(f.ctx, f.mapBefore.Space)
}

func (f *spaceOutageFixture) checkRefreshState(t *testing.T, h *Hub, active, suspended bool) {
	t.Helper()
	id := f.mapBefore.Space
	_, ok := h.SpaceAuthority(id)
	messageSyncEqual(t, ok, active)
	messageSyncEqual(t, h.grants(id, f.self, f.target), active)
	messageSyncEqual(t, h.refusedByDirectory(id), suspended)
	stored, err := h.store.SpaceMapSuspended(f.ctx, id)
	messageWorkerOK(t, err)
	messageSyncEqual(t, stored, suspended)
	mark, err := h.store.SpaceMapMark(f.ctx, id)
	messageWorkerOK(t, err)
	messageSyncEqual(t, mark, f.mapBefore.Mark())
}

func (f *spaceOutageFixture) checkRestoredRefresh(t *testing.T, active, suspended bool) {
	t.Helper()
	h := New(f.hub.store, 0, slog.Default())
	defer h.authority.close()
	clock := realSpaceTiming()
	clock.Now = f.timing().Now
	h.SetSpaceTiming(clock)
	h.restoreSpaceMaps(f.ctx)
	f.checkRefreshState(t, h, active, suspended)
}

func TestSpaceRefreshHTTPOutageKeepsMap(t *testing.T) {
	for name, body := range map[string]string{
		"empty":         "",
		"portal":        "<html>Access blocked</html>",
		"other-code":    `{"error":"access_denied"}`,
		"different-key": `{"code":"forbidden"}`,
		"capital-key":   `{"Error":"forbidden"}`,
		"capital-value": `{"error":"Forbidden"}`,
		"non-string":    `{"error":403}`,
		"extra-field":   `{"error":"forbidden","source":"proxy"}`,
		"repeat-key":    `{"error":"proxy","error":"forbidden"}`,
		"extra-object":  `{"error":"forbidden"}{}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newSpaceOutageFixture(t)
			changes := 0
			f.hub.OnSpaceChange(func(string) { changes++ })
			if err := f.refreshHTTP(403, body); err == nil {
				t.Fatal("unrecognized 403 did not report a refresh failure")
			}
			f.checkRefreshState(t, f.hub, true, false)
			messageSyncEqual(t, changes, 0)
			reason := f.hub.SpaceRefreshError(f.mapBefore.Space)
			if !strings.Contains(reason, "403") || strings.Contains(reason, "directory answered 403 forbidden") {
				t.Fatalf("unrecognized 403 reported as %q", reason)
			}
			f.reconcile(t, f.hub, f.epoch)
		})
	}
}

func TestSpaceRefreshHTTPOutageDoesNotExtendExpiry(t *testing.T) {
	f := newSpaceOutageFixture(t)
	for _, reply := range []mapRefreshResponse{{502, `{"error":"forbidden"}`}, {403, "proxy"}} {
		if err := f.refreshHTTP(reply.status, reply.body); err == nil {
			t.Fatalf("expected refresh failure for HTTP %d", reply.status)
		}
		f.checkRefreshState(t, f.hub, true, false)
	}
	f.checkRestoredRefresh(t, true, false)
	f.now = time.UnixMilli(f.mapBefore.ExpiresAt)
	f.lapse()
	f.checkRefreshState(t, f.hub, false, false)
	f.checkRestoredRefresh(t, false, false)
	f.reconcile(t, f.hub, f.epoch)
}

func TestSpaceRefreshHTTPRefusalNeedsVerifiedRecovery(t *testing.T) {
	f := newSpaceOutageFixture(t)
	var changes []string
	f.hub.OnSpaceChange(func(id string) { changes = append(changes, id) })
	for _, reply := range []mapRefreshResponse{
		{403, "{\"error\":\"forbidden\"}\n"},
		{403, "proxy"},
		{200, "{}"},
	} {
		if err := f.refreshHTTP(reply.status, reply.body); err == nil {
			t.Fatalf("expected failure for HTTP %d %q", reply.status, reply.body)
		}
		f.checkRefreshState(t, f.hub, false, true)
		f.checkRestoredRefresh(t, false, true)
		messageSyncEqual(t, len(changes), 1)
	}
	body, err := json.Marshal(f.mapBefore)
	messageWorkerOK(t, err)
	messageWorkerOK(t, f.refreshHTTP(200, string(body)))
	f.checkRefreshState(t, f.hub, true, false)
	f.checkRestoredRefresh(t, true, false)
	messageSyncEqual(t, f.hub.SpaceRefreshError(f.mapBefore.Space), "")
	messageSyncEqual(t, len(changes), 2)
	messageSyncEqual(t, changes[0], f.mapBefore.Space)
	messageSyncEqual(t, changes[1], f.mapBefore.Space)
}
