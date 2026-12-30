package pairbook

import (
	"errors"
	"testing"
	"time"
)

func TestPeriodSaysWhichWayARecordIsOutside(t *testing.T) {
	issued := time.UnixMilli(1_800_000_000_000)
	p := period{Millis(issued), Millis(issued.Add(time.Hour))}
	for _, c := range []struct {
		name string
		at   time.Time
		want error
	}{
		{"a millisecond early", issued.Add(-time.Millisecond), ErrNotYetValid},
		{"when issued", issued, nil},
		{"the last millisecond", issued.Add(time.Hour - time.Millisecond), nil},
		{"when it expires", issued.Add(time.Hour), ErrExpired},
	} {
		if err := p.check(time.Hour, c.at); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if err := p.check(time.Hour-time.Millisecond, issued); !errors.Is(err, ErrInvalid) {
		t.Errorf("a period longer than allowed: %v", err)
	}
}

func TestStampSaysWhichWayItIsTooFar(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	for _, c := range []struct {
		name string
		at   time.Time
		want error
	}{
		{"as late as allowed", now.Add(RequestSkew), nil},
		{"later", now.Add(RequestSkew + time.Millisecond), ErrNotYetValid},
		{"as early as allowed", now.Add(-RequestSkew), nil},
		{"earlier", now.Add(-RequestSkew - time.Millisecond), ErrExpired},
	} {
		if err := stamp(Millis(c.at)).near(RequestSkew, now); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}
