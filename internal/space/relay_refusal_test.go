package space

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// dialRefusing dials a relay that answers with refuse.
func dialRefusing(t *testing.T, refuse http.HandlerFunc) error {
	t.Helper()
	srv := httptest.NewServer(refuse)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	end := RelayEnd{Grant: func(context.Context, string) (RelayGrant, error) { return RelayGrant{URL: srv.URL}, nil }}
	_, err := DialRelay(ctx, end, "sha256:target")
	return err
}

func closing(reason string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{relaySubprotocol}})
		if err == nil {
			ws.Close(websocket.StatusTryAgainLater, reason)
		}
	}
}

func unavailable(header string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if header != "" {
			w.Header().Set("Pairbook-Relay-Refusal", header)
		}
		http.Error(w, "relay capacity", http.StatusServiceUnavailable)
	}
}

func TestDialKeepsTheRelaysReason(t *testing.T) {
	for _, reason := range []string{RelayIsFull, RelaySpaceFull, RelayWorkspaceFull, RelayTooManyAttempts} {
		for how, answer := range map[string]http.HandlerFunc{"close": closing(reason), "503": unavailable(reason)} {
			err := dialRefusing(t, answer)
			if got, ok := RelayRefusedFor(err); !ok || got != reason {
				t.Errorf("%s by %s: %v", reason, how, err)
			}
			if !errors.Is(err, ErrRelayFull) {
				t.Errorf("%s by %s is no ErrRelayFull", reason, how)
			}
		}
	}
}

// An older relay, or words this side doesn't know: full, without a reason,
// and never the relay's own text.
func TestDialWithoutAKnownReason(t *testing.T) {
	for how, answer := range map[string]http.HandlerFunc{
		"an older relay": closing("capacity"), "no reason": closing(""),
		"unknown close": closing("secret-host.example"), "unknown header": unavailable("secret-host.example"),
	} {
		err := dialRefusing(t, answer)
		if _, ok := RelayRefusedFor(err); ok || !errors.Is(err, ErrRelayFull) {
			t.Errorf("%s: %v", how, err)
		}
		if strings.Contains(err.Error(), "secret-host") {
			t.Errorf("%s: the relay's text went on: %v", how, err)
		}
	}
}

// A 503 without the header is as likely the proxy's: nothing says the relay
// is full.
func TestAPlain503IsNoRefusal(t *testing.T) {
	if err := dialRefusing(t, unavailable("")); err == nil || errors.Is(err, ErrRelayFull) {
		t.Errorf("got %v", err)
	}
}
