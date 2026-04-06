package core

import (
	"math"

	"github.com/asifr/quant-trading/internal/models"
)

// CalculateATR calculates the Average True Range for a slice of candles.
// Uses simple moving average for ATR calculation.
func CalculateATR(candles models.CandleSlice, period int) []float64 {
	n := len(candles)
	if n == 0 {
		return nil
	}

	atr := make([]float64, n)
	tr := make([]float64, n)

	// Calculate True Range for each candle
	for i := 0; i < n; i++ {
		high := candles[i].High
		low := candles[i].Low

		if i == 0 {
			// First candle: TR = High - Low
			tr[i] = high - low
		} else {
			prevClose := candles[i-1].Close
			// TR = max(High-Low, |High-PrevClose|, |Low-PrevClose|)
			tr1 := high - low
			tr2 := math.Abs(high - prevClose)
			tr3 := math.Abs(low - prevClose)
			tr[i] = math.Max(tr1, math.Max(tr2, tr3))
		}
	}

	// Calculate ATR using simple moving average
	for i := 0; i < n; i++ {
		if i < period-1 {
			// Not enough data for full period, use available data
			sum := 0.0
			for j := 0; j <= i; j++ {
				sum += tr[j]
			}
			atr[i] = sum / float64(i+1)
		} else {
			// Full period available
			sum := 0.0
			for j := i - period + 1; j <= i; j++ {
				sum += tr[j]
			}
			atr[i] = sum / float64(period)
		}
	}

	return atr
}

// GetEffectiveHighLow returns the effective high/low for a candle.
// For manipulation candles (large wicks + abnormal range), uses body instead of full range.
func GetEffectiveHighLow(
	candle *models.Candle,
	atrValue float64,
	manipulationWickThreshold float64,
	manipulationATRMultiplier float64,
) (effectiveHigh, effectiveLow float64) {
	high := candle.High
	low := candle.Low

	candleRange := high - low
	if candleRange <= 0 {
		return high, low
	}

	// Calculate wick ratio
	wickRatio := candle.WickRatio()

	// Check if manipulation candle:
	// - Wick ratio > threshold (default 65%)
	// - Range >= ATR multiplier × ATR (default 3x)
	isManipulation := wickRatio > manipulationWickThreshold &&
		atrValue > 0 &&
		candleRange >= manipulationATRMultiplier*atrValue

	if isManipulation {
		// Use body instead of full range
		return candle.BodyHigh(), candle.BodyLow()
	}

	return high, low
}
