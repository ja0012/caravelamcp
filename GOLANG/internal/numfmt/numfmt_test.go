package numfmt

import (
	"math"
	"testing"
)

func TestRound(t *testing.T) {
	cases := []struct {
		f      float64
		places int
		want   float64
	}{
		{0.21839080459770116, 4, 0.2184},
		{1.0229885057471264, 2, 1.02},
		{2.5, 0, 3}, // math.Round: half away from zero
		{-2.5, 0, -3},
		{0.005, 2, 0.01},
		{123.456, 1, 123.5},
		{10, 2, 10},
	}
	for _, c := range cases {
		if got := Round(c.f, c.places); got != c.want {
			t.Errorf("Round(%v, %d) = %v, want %v", c.f, c.places, got, c.want)
		}
	}
}

func TestRoundNonFinitePassthrough(t *testing.T) {
	if got := Round(math.NaN(), 2); !math.IsNaN(got) {
		t.Errorf("NaN not preserved: %v", got)
	}
	for _, inf := range []float64{math.Inf(1), math.Inf(-1)} {
		if got := Round(inf, 2); got != inf {
			t.Errorf("Round(%v) = %v", inf, got)
		}
	}
}
