package main

import "testing"

func TestPercentileEdges(t *testing.T) {
	cases := []struct {
		name   string
		sorted []float64
		p      float64
		want   float64
	}{
		{"empty", nil, 50, 0},
		{"single", []float64{7.5}, 95, 7.5},
		{"median of four", []float64{1, 2, 3, 4}, 50, 2},
		{"p95 clamps to last", []float64{1, 2, 3, 4}, 95, 4},
		{"p100 clamps to last", []float64{1, 2, 3, 4}, 100, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := percentile(tc.sorted, tc.p); got != tc.want {
				t.Fatalf("percentile(%v, %v) = %v, want %v", tc.sorted, tc.p, got, tc.want)
			}
		})
	}
}
