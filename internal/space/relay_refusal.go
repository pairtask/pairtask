package space

import (
	"errors"
	"net/http"

	"github.com/coder/websocket"
)

// RelayRefusal is a relay that didn't take a connection for want of room or
// for too many attempts (#793). It is an ErrRelayFull, which is all that an
// older relay says.
type RelayRefusal struct{ Reason string }

// Why a relay refuses, as it names it.
const (
	RelayIsFull          = "relay_full"
	RelaySpaceFull       = "space_full"
	RelayWorkspaceFull   = "workspace_full"
	RelayTooManyAttempts = "too_many_attempts"
)

// relayRefusalHeader carries the reason on the 503 a full relay answers
// before the WebSocket opens.
const relayRefusalHeader = "Pairbook-Relay-Refusal"

var relayRefusals = map[string]bool{RelayIsFull: true, RelaySpaceFull: true, RelayWorkspaceFull: true, RelayTooManyAttempts: true}

func (r RelayRefusal) Error() string { return ErrRelayFull.Error() + ": " + r.Reason }
func (r RelayRefusal) Unwrap() error { return ErrRelayFull }

// relayRefusal is the refusal reason names: a RelayRefusal for a word this
// side knows, else ErrRelayFull. The relay's own text goes no further.
func relayRefusal(reason string) error {
	if relayRefusals[reason] {
		return RelayRefusal{reason}
	}
	return ErrRelayFull
}

// refusedBeforeOpening is err, or the refusal in the answer the relay gave
// instead of opening the WebSocket. A 503 without the relay's own header can
// come from a proxy in front of it, and stays what it was.
func refusedBeforeOpening(resp *http.Response, err error) error {
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		return err
	}
	if reason := resp.Header.Get(relayRefusalHeader); reason != "" {
		return relayRefusal(reason)
	}
	return err
}

// closeReason is the reason a close frame gave.
func closeReason(err error) string {
	var closed websocket.CloseError
	if errors.As(err, &closed) {
		return closed.Reason
	}
	return ""
}

// RelayRefusedFor is why the relay refused, when err says so.
func RelayRefusedFor(err error) (string, bool) {
	var r RelayRefusal
	if errors.As(err, &r) {
		return r.Reason, true
	}
	return "", false
}
