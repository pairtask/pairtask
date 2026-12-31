package view

import (
	"testing"
	"time"
)

// A paused permission says since when and whose member list expired; an
// agent that doesn't say keeps the older words.
func TestPausedKeySaysSinceWhen(t *testing.T) {
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	since := now.Add(-2 * time.Hour)
	c := clock{h24: true, loc: time.UTC, now: now}
	paused := personKey{Accepted: true, Tasks: true, TasksPaused: true}
	named := paused
	named.PausedSince, named.PausedSpace = &since, "Studio"
	unnamed := named
	unnamed.PausedSpace = ""
	for _, tc := range []struct {
		key  personKey
		want string
	}{
		{paused, "Accepted key · Tasks paused until Pairbook confirms this machine is yours again."},
		{named, "Accepted key · Tasks paused since 07:00: the member list of Studio expired and hasn't been renewed."},
		{unnamed, "Accepted key · Tasks paused since 07:00: its space's member list expired and hasn't been renewed."},
	} {
		if got := standing(tc.key, c); got != tc.want {
			t.Errorf("standing %q, want %q", got, tc.want)
		}
	}
	if got := yoursSummary(paused); got != "Accepted key · tasks paused" {
		t.Errorf("summary %q", got)
	}
}
