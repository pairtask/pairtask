package hub

import (
	"errors"
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// A protocol failure logs its fixed phrase beside the class; anything that
// isn't a short lower-case phrase, or isn't a protocol error, logs none.
func TestSyncDetailIsTheProtocolErrorsFixedPhraseOnly(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: refusal class or reason", messaging.ErrProtocol), "refusal class or reason"},
		{fmt.Errorf("message n=15: %w", fmt.Errorf("%w: answer for another message", messaging.ErrProtocol)), "answer for another message"},
		{fmt.Errorf("%w: route to Alice-7", messaging.ErrProtocol), ""},
		{errors.New("protocol error: refusal class or reason"), ""},
		{nil, ""},
	} {
		if got := SyncDetail(c.err); got != c.want {
			t.Errorf("%v: got %q, want %q", c.err, got, c.want)
		}
	}
}
