package exchange

import (
	"fmt"
	"math"
	"strings"
)

func roundToDecimals(v float64, decimals int) float64 {
	if decimals <= 0 {
		return math.Round(v)
	}
	pow := math.Pow10(decimals)
	return math.Round(v*pow) / pow
}

func roundToStep(v float64, step float64) float64 {
	if step <= 0 {
		return v
	}

	// Calculate how many decimal places the step has
	stepStr := fmt.Sprintf("%.10f", step)
	parts := strings.Split(stepStr, ".")
	if len(parts) != 2 {
		// Integer step, use simple rounding
		return math.Round(v/step) * step
	}

	// Count decimal places in step
	decimals := 0
	for i := len(parts[1]) - 1; i >= 0; i-- {
		if parts[1][i] != '0' {
			decimals = i + 1
			break
		}
	}

	// Round to step and then round to appropriate decimal places
	rounded := math.Round(v/step) * step

	// Apply decimal precision to avoid floating point artifacts
	multiplier := math.Pow(10, float64(decimals))
	return math.Round(rounded*multiplier) / multiplier
}

func decimalsFromIncrement(inc float64) int {
	if inc <= 0 {
		return 0
	}
	// e.g. 0.001 -> 3 decimals, 0.1 -> 1
	s := math.Abs(inc)
	dec := 0
	for s < 1 && dec < 12 {
		s *= 10
		dec++
		// tolerate floating drift
		if math.Abs(s-math.Round(s)) < 1e-9 {
			break
		}
	}
	return dec
}
