package protocol

import "testing"

func TestStatsRequestResolve(t *testing.T) {
	for _, tc := range []struct {
		r    *StatsRequest
		want StatsRequest
	}{
		{nil, StatsRequest{1, StatsRoutesListed}}, {&StatsRequest{}, StatsRequest{1, StatsRoutesListed}},
		{&StatsRequest{Days: 7}, StatsRequest{7, StatsRoutesListed}}, {&StatsRequest{Days: 30, Routes: StatsRoutesMax}, StatsRequest{30, StatsRoutesMax}},
	} {
		if got, err := tc.r.Resolve(); err != nil || got != tc.want {
			t.Errorf("%+v: %+v, %v", tc.r, got, err)
		}
	}
	for _, r := range []StatsRequest{{Days: 2}, {Days: -1}, {Routes: -1}, {Routes: StatsRoutesMax + 1}} {
		if _, err := r.Resolve(); err == nil {
			t.Errorf("%+v was taken", r)
		}
	}
}
