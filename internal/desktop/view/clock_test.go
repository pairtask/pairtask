package view

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestClockInWindowZone(t *testing.T) {
	for _, tc := range []struct {
		zone, now, at, want string
	}{
		{"Europe/Berlin", "2026-12-21T07:06Z", "2026-12-21T07:00Z", "08:00"},
		{"Europe/Berlin", "2026-12-20T23:06Z", "2026-12-20T22:59Z", "yesterday 23:59"},
		{"America/Los_Angeles", "2026-12-21T01:06Z", "2026-12-20T23:59Z", "15:59"},
		{"Asia/Kathmandu", "2026-12-21T07:06Z", "2026-12-21T07:00Z", "12:45"},
		{"Europe/Berlin", "2026-03-29T01:06Z", "2026-03-29T00:55Z", "01:55"},
		{"Europe/Berlin", "2026-03-29T01:06Z", "2026-03-29T01:05Z", "03:05"},
		{"Europe/Berlin", "2026-03-29T22:04Z", "2026-03-28T22:55Z", "28 Mar"},
		{"Europe/Berlin", "2026-10-25T23:04Z", "2026-10-24T22:55Z", "yesterday 00:55"},
		{"", "2026-12-21T07:06Z", "2026-12-21T07:00Z", "07:00"},
		{"Unknown/Region", "2026-12-21T07:06Z", "2026-12-21T07:00Z", "07:00"},
	} {
		t.Run(tc.zone+"/"+tc.at, func(t *testing.T) {
			local := Local{Clock: Clock{H24: true, Zone: tc.zone}, Now: clockInstant(t, tc.now).Format(time.RFC3339)}
			at := clockInstant(t, tc.at)
			if got := clockOf(local).at(&at); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func clockInstant(t *testing.T, text string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02T15:04Z07:00", text)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The same inbox can be shown again after the laptop changes time zones.
// Return a fresh header and Recent time even if the previous revision is known.
func TestWindowZoneChangeRefreshesPeer(t *testing.T) {
	c := readWindowCase(t, "labels-and-recent")
	session := &Session{}
	ask := func(zone, since string) Answer {
		t.Helper()
		req := map[string]any{
			"id": 1, "view": "peer", "key": c.Key, "tools": c.Tools, "since": since,
			"local": map[string]any{"now": c.Local.Now, "clock": map[string]any{"h24": true, "zone": zone}},
		}
		line, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		return answer(line, session)
	}
	first := ask("UTC", "")
	local := ask("Europe/Berlin", first.Rev)
	if !refreshed(first, local) {
		t.Fatalf("no updated peer on time zone change, error %q", local.Error)
	}
	if got := local.Peer.ClockZone; got != "Europe/Berlin" {
		t.Fatalf("window asked for Europe/Berlin, got %q", got)
	}
	status, recent := local.Peer.Status.Text, local.Peer.Overview.Recent[0].When
	if !strings.HasSuffix(status, "last message 19:44") {
		t.Fatalf("wrong local time in the status %q", status)
	}
	if recent != "19:44" {
		t.Fatalf("wrong local time in Recent %q", recent)
	}
}

// refreshed: the second answer is a new peer view with something in Recent.
func refreshed(first, second Answer) bool {
	return second.Peer != nil && second.Rev != first.Rev && len(second.Peer.Overview.Recent) > 0
}
