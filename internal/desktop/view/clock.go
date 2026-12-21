package view

import (
	"fmt"
	"time"
)

// clock writes times as model.js does, in this Mac's style: "09:11" (or
// "9:11 AM"), "8 Dec", "8 Dec 2025". Only en_GB's day-month order is
// written in v0; other locales are the parity fixtures' next cases.
type clock struct {
	h24 bool
	now time.Time
	loc *time.Location
}

// Window clocks follow the selected time zone through daylight saving.
// Older clients omit it and retain the original UTC output.
func windowZone(name string) *time.Location {
	if name == "" || name == "Local" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func clockOf(local Local) clock {
	c := clock{h24: local.Clock.H24, loc: windowZone(local.Clock.Zone), now: time.Now()}
	if t, err := time.Parse(time.RFC3339, local.Now); err == nil {
		c.now = t
	}
	c.now = c.now.In(c.loc)
	return c
}

func (c clock) timeOfDay(t time.Time) string {
	t = t.In(c.loc)
	if c.h24 {
		return t.Format("15:04")
	}
	return t.Format("03:04 PM")
}

// dayOf is "8 Dec", with the year when it isn't this one.
func (c clock) dayOf(t time.Time) string {
	t = t.In(c.loc)
	if t.Year() == c.now.Year() {
		return fmt.Sprintf("%d %s", t.Day(), t.Format("Jan"))
	}
	return fmt.Sprintf("%d %s %d", t.Day(), t.Format("Jan"), t.Year())
}

func (c clock) sameDay(t time.Time) bool {
	y1, m1, d1 := t.In(c.loc).Date()
	y2, m2, d2 := c.now.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

// moment is "09:11" today, else "8 Dec 09:11".
func (c clock) moment(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	if c.sameDay(*t) {
		return c.timeOfDay(*t)
	}
	return c.dayOf(*t) + " " + c.timeOfDay(*t)
}

// at is a time as model.js's clock writes it: today's time, "yesterday
// 09:11", else the date.
func (c clock) at(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	if c.sameDay(*t) {
		return c.timeOfDay(*t)
	}
	if y := t.In(c.loc).AddDate(0, 0, 1); c.sameDay(y) {
		return "yesterday " + c.timeOfDay(*t)
	}
	return c.dayOf(*t)
}
