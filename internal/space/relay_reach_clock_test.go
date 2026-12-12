package space_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

func TestRelayReachCanBePublishedWithinRequestClockSkew(t *testing.T) {
	const lifetime = 30 * time.Minute
	key := clientKey("relay workspace")
	c := client(t, key, func(r *http.Request) (*http.Response, error) {
		data := readRequest(t, r)
		record := decode[pairbook.SignedRelayReach](t, data)
		if duration := time.Duration(record.ExpiresAt-record.IssuedAt) * time.Millisecond; duration != lifetime {
			t.Fatalf("relay reach validity = %v, want %v", duration, lifetime)
		}
		auth, err := pairbook.ParseHeader(r.Header.Get("Authorization"), pairbook.HTTPRequest{
			Method: r.Method, Target: r.URL.RequestURI(), Body: data,
		})
		requireOK(t, err)
		for _, skew := range []time.Duration{-pairbook.RequestSkew, -time.Millisecond, 0, pairbook.RequestSkew} {
			directoryNow := clientNow.Add(skew)
			requireOK(t, auth.Verify(r.Method, r.URL.RequestURI(), data, directoryNow))
			if err := record.Verify(spaceID, directoryNow); err != nil {
				t.Fatalf("record rejected when directory clock differs by %v: %v", skew, err)
			}
			if err := record.Verify(spaceID, directoryNow.Add(lifetime/2)); err != nil {
				t.Fatalf("record expired before renewal when directory clock differs by %v: %v", skew, err)
			}
		}
		return response(http.StatusOK, nil), nil
	})
	requireOK(t, c.PublishRelayReach(clientContext, pin(), []string{"0123456789abcdef0123456789abcdef"}, lifetime))
}
