// Package numfmt has the one number helper the service packages share:
// rounding to a fixed number of decimal places for tool output. Google's
// APIs return full float64 precision (a CTR of 0.21839080459770116, a
// position of 1.0229885057471264); an agent reading that spends tokens
// on noise. Tools round before returning.
package numfmt

import "math"

// Round returns f rounded to places decimal places. Round(0.218390, 4) is
// 0.2184; Round(1.02298, 2) is 1.02. NaN and Inf pass through unchanged.
func Round(f float64, places int) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return f
	}
	p := math.Pow10(places)
	return math.Round(f*p) / p
}
