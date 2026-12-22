package location

import "testing"

func TestAccuracyFilterConfigurable(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		limit float64
		acc   *float64
		want  bool
	}{
		{0, nil, true}, // evaluator lat/lng-only ping: always trusted
		{0, f(100), true},
		{0, f(100.5), false}, // default 100 m
		{25, f(25), true},
		{25, f(30), false},
		{-1, f(5000), true}, // filter off
		{-1, nil, true},
	}
	for _, c := range cases {
		s := &Service{MaxAccuracyM: c.limit}
		if got := s.trustworthy(c.acc); got != c.want {
			t.Errorf("limit=%v acc=%v: got %v want %v", c.limit, c.acc, got, c.want)
		}
	}
}
