// Package core provides Order Block detection for identifying consolidation followed by impulsive moves.
package core

import (
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog"
)

// OrderBlockConfig is an alias for models.OrderBlockConfig for backward compatibility.
type OrderBlockConfig = models.OrderBlockConfig

// OrderBlockResult is an alias for models.OrderBlockResult for backward compatibility.
type OrderBlockResult = models.OrderBlockResult

// ImpulsiveMove is an alias for models.ImpulsiveMove for backward compatibility.
type ImpulsiveMove = models.ImpulsiveMove

// DefaultOrderBlockConfig returns sensible defaults for Order Block detection.
func DefaultOrderBlockConfig() OrderBlockConfig {
	return OrderBlockConfig{
		MinImpulsive:      2,
		MaxLookback:       200,
		DisplacementMult:  2.0,
		MaxOppositeInMove: 2,
		ATRPeriod:         14,
		ATRMultiplier:     0.786,
		SwingLookback:     5,
	}
}

// OrderBlockDetector detects Order Blocks (consolidation followed by impulsive moves).
type OrderBlockDetector struct {
	config OrderBlockConfig
	log    zerolog.Logger
}

// Compile-time interface verification
var _ interfaces.OrderBlockDetector = (*OrderBlockDetector)(nil)

// NewOrderBlockDetector creates a new Order Block detector.
func NewOrderBlockDetector(cfg OrderBlockConfig, log zerolog.Logger) *OrderBlockDetector {
	return &OrderBlockDetector{
		config: cfg,
		log:    log,
	}
}

// DetectOrderBlocks finds all Order Blocks in the candle data for the given direction.
// Returns a slice of detected Order Blocks, sorted by recency (most recent first).
func (d *OrderBlockDetector) DetectOrderBlocks(candles models.CandleSlice, direction string) []OrderBlockResult {
	if len(candles) < 5 {
		return nil
	}

	impulsiveColor := d.getImpulsiveColor(direction)
	return d.findOrderBlocks(candles, impulsiveColor, direction)
}

// DetectAllOrderBlocks finds Order Blocks in both directions.
func (d *OrderBlockDetector) DetectAllOrderBlocks(candles models.CandleSlice) []OrderBlockResult {
	bullish := d.DetectOrderBlocks(candles, models.DirectionBullish)
	bearish := d.DetectOrderBlocks(candles, models.DirectionBearish)

	all := make([]OrderBlockResult, 0, len(bullish)+len(bearish))
	all = append(all, bullish...)
	all = append(all, bearish...)

	return all
}

// getImpulsiveColor determines which candle color to look for based on direction.
func (d *OrderBlockDetector) getImpulsiveColor(direction string) string {
	if direction == models.DirectionBullish {
		return models.CandleColorBullish
	}
	return models.CandleColorBearish
}

// findOrderBlocks scans candles for Order Blocks using the algorithm:
// 1. Go backwards from most recent candle
// 2. Track consecutive impulsive candles (allowing up to MaxOppositeInMove opposite candles in between)
// 3. When we hit MaxOppositeInMove+1 consecutive opposite candles, the FIRST opposite candle is the OB
// 4. Validate with displacement check
func (d *OrderBlockDetector) findOrderBlocks(candles models.CandleSlice, impulsiveColor, direction string) []OrderBlockResult {
	var results []OrderBlockResult
	foundOBIndices := make(map[int]bool)

	lastIdx := len(candles) - 1
	earliestIdx := d.calculateEarliestIdx(lastIdx)

	d.log.Debug().
		Int("min_impulsive", d.config.MinImpulsive).
		Int("max_lookback", d.config.MaxLookback).
		Float64("displacement_mult", d.config.DisplacementMult).
		Int("max_opposite_in_move", d.config.MaxOppositeInMove).
		Int("last_idx", lastIdx).
		Int("earliest_idx", earliestIdx).
		Str("impulsive_color", impulsiveColor).
		Str("direction", direction).
		Msg("Searching for Order Blocks")

	i := lastIdx
	for i >= earliestIdx+d.config.MinImpulsive {
		if !d.isImpulsiveCandle(candles[i], impulsiveColor) {
			i--
			continue
		}

		move := d.trackImpulsiveMoveBackwards(candles, i, earliestIdx, impulsiveColor)
		if move == nil {
			i--
			continue
		}

		obCandleIdx := move.OBCandleIdx
		if obCandleIdx < 0 || obCandleIdx >= len(candles) {
			i--
			continue
		}

		obCandle := candles[obCandleIdx]
		obRange := d.calculateCandleRange(obCandle)
		if obRange == 0 {
			i = obCandleIdx - 1
			continue
		}

		displacement := d.calculateDisplacement(obCandle, candles[move.EndIdx], impulsiveColor)
		if !d.isDisplacementSufficient(displacement, obRange) {
			i = obCandleIdx - 1
			continue
		}

		if foundOBIndices[obCandleIdx] {
			i = obCandleIdx - 1
			continue
		}

		if !d.validateBreakOfStructure(candles, obCandleIdx, move.EndIdx, direction) {
			i = obCandleIdx - 1
			continue
		}

		foundOBIndices[obCandleIdx] = true

		result := d.createOrderBlockResult(candles, obCandle, obCandleIdx, move, direction, displacement, obRange, lastIdx)
		results = append(results, result)

		d.log.Debug().
			Int("ob_idx", obCandleIdx).
			Float64("ob_high", result.High).
			Float64("ob_low", result.Low).
			Float64("displacement_ratio", result.Strength).
			Int("impulsive_count", move.Count).
			Str("direction", direction).
			Msg("Order Block found")

		i--
	}

	return results
}

// validateBreakOfStructure checks if the impulsive move after the OB breaks a previous swing point.
func (d *OrderBlockDetector) validateBreakOfStructure(candles models.CandleSlice, obIdx, moveEndIdx int, direction string) bool {
	lookback := d.config.SwingLookback
	if lookback == 0 {
		lookback = 5
	}

	searchStart := obIdx - 1
	searchEnd := obIdx - lookback
	if searchEnd < 0 {
		searchEnd = 0
	}

	if searchStart < 0 || searchStart >= len(candles) {
		return false
	}

	if direction == models.DirectionBearish {
		var previousSwingLow float64
		swingFound := false

		for i := searchStart; i >= searchEnd; i-- {
			if i <= 0 || i >= len(candles)-1 {
				continue
			}
			if candles[i].Low < candles[i-1].Low && candles[i].Low < candles[i+1].Low {
				previousSwingLow = candles[i].Low
				swingFound = true
				break
			}
		}

		if !swingFound {
			previousSwingLow = candles[searchStart].Low
			for i := searchStart; i >= searchEnd; i-- {
				if candles[i].Low < previousSwingLow {
					previousSwingLow = candles[i].Low
				}
			}
		}

		for i := obIdx; i <= moveEndIdx && i < len(candles); i++ {
			if candles[i].Close < previousSwingLow {
				return true
			}
		}
	} else {
		var previousSwingHigh float64
		swingFound := false

		for i := searchStart; i >= searchEnd; i-- {
			if i <= 0 || i >= len(candles)-1 {
				continue
			}
			if candles[i].High > candles[i-1].High && candles[i].High > candles[i+1].High {
				previousSwingHigh = candles[i].High
				swingFound = true
				break
			}
		}

		if !swingFound {
			previousSwingHigh = candles[searchStart].High
			for i := searchStart; i >= searchEnd; i-- {
				if candles[i].High > previousSwingHigh {
					previousSwingHigh = candles[i].High
				}
			}
		}

		for i := obIdx; i <= moveEndIdx && i < len(candles); i++ {
			if candles[i].Close > previousSwingHigh {
				return true
			}
		}
	}

	return false
}

// trackImpulsiveMoveBackwards tracks an impulsive move backwards from startIdx.
func (d *OrderBlockDetector) trackImpulsiveMoveBackwards(candles models.CandleSlice, startIdx, earliestIdx int, impulsiveColor string) *ImpulsiveMove {
	filteredIndices := d.filterEngulfedCandles(candles, startIdx, earliestIdx)

	if len(filteredIndices) < 2 {
		return nil
	}

	move := &ImpulsiveMove{
		EndIdx: startIdx,
		Count:  1,
	}

	consecutiveOpposite := 0
	firstOppositeIdx := -1
	totalOppositeInMove := 0

	for i := 0; i < len(filteredIndices)-1; i++ {
		j := filteredIndices[i+1]

		if d.isImpulsiveCandle(candles[j], impulsiveColor) {
			move.Count++
			if consecutiveOpposite > 0 {
				totalOppositeInMove += consecutiveOpposite
				consecutiveOpposite = 0
				firstOppositeIdx = -1
			}
		} else {
			consecutiveOpposite++
			if consecutiveOpposite == 1 {
				firstOppositeIdx = j
			}

			if consecutiveOpposite > d.config.MaxOppositeInMove {
				if firstOppositeIdx >= 0 && move.Count >= d.config.MinImpulsive {
					obIdx := d.findExtremeOppositeInRange(candles, firstOppositeIdx, startIdx, impulsiveColor)
					move.OBCandleIdx = obIdx
					move.OppositeCount = totalOppositeInMove
					return move
				}
				return nil
			}
		}
	}

	return nil
}

// filterEngulfedCandles returns indices of "significant" candles, filtering out engulfed ones.
func (d *OrderBlockDetector) filterEngulfedCandles(candles models.CandleSlice, startIdx, earliestIdx int) []int {
	var result []int
	result = append(result, startIdx)

	anchorIdx := startIdx

	for j := startIdx - 1; j >= earliestIdx; j-- {
		anchorCandle := candles[anchorIdx]
		currentCandle := candles[j]

		if d.isBodyEngulfedByAnchor(currentCandle, anchorCandle) {
			continue
		}

		result = append(result, j)
		anchorIdx = j
	}

	return result
}

// isBodyEngulfedByAnchor checks if a candle's body is completely within the anchor candle's body range.
func (d *OrderBlockDetector) isBodyEngulfedByAnchor(candle, anchor models.Candle) bool {
	candleBodyHigh := candle.BodyHigh()
	candleBodyLow := candle.BodyLow()
	anchorBodyHigh := anchor.BodyHigh()
	anchorBodyLow := anchor.BodyLow()

	return candleBodyHigh <= anchorBodyHigh && candleBodyLow >= anchorBodyLow
}

// findExtremeOppositeInRange finds the OPPOSITE candle with the extreme body in the range.
func (d *OrderBlockDetector) findExtremeOppositeInRange(candles models.CandleSlice, startIdx, endIdx int, impulsiveColor string) int {
	bestIdx := startIdx

	if impulsiveColor == models.CandleColorBearish {
		highestClose := candles[startIdx].Close
		for i := startIdx; i <= endIdx; i++ {
			if candles[i].IsBullish() {
				if candles[i].Close > highestClose {
					highestClose = candles[i].Close
					bestIdx = i
				}
			}
		}
	} else {
		lowestClose := candles[startIdx].Close
		for i := startIdx; i <= endIdx; i++ {
			if candles[i].IsBearish() {
				if candles[i].Close < lowestClose {
					lowestClose = candles[i].Close
					bestIdx = i
				}
			}
		}
	}

	return bestIdx
}

// calculateEarliestIdx calculates the earliest index to search.
func (d *OrderBlockDetector) calculateEarliestIdx(lastIdx int) int {
	earliestIdx := lastIdx - d.config.MaxLookback
	if earliestIdx < 0 {
		earliestIdx = 0
	}
	return earliestIdx
}

// isImpulsiveCandle checks if a candle matches the impulsive color.
func (d *OrderBlockDetector) isImpulsiveCandle(c models.Candle, impulsiveColor string) bool {
	if impulsiveColor == models.CandleColorBearish {
		return c.IsBearish()
	}
	return c.IsBullish()
}

// calculateCandleRange calculates the full range of a candle (High - Low).
func (d *OrderBlockDetector) calculateCandleRange(c models.Candle) float64 {
	return c.High - c.Low
}

// calculateDisplacement calculates the displacement from OB candle to the close of the last impulsive candle.
func (d *OrderBlockDetector) calculateDisplacement(obCandle, lastImpulsiveCandle models.Candle, impulsiveColor string) float64 {
	if impulsiveColor == models.CandleColorBearish {
		return obCandle.Low - lastImpulsiveCandle.Close
	}
	return lastImpulsiveCandle.Close - obCandle.High
}

// isDisplacementSufficient checks if displacement meets the minimum requirement.
func (d *OrderBlockDetector) isDisplacementSufficient(displacement, obBody float64) bool {
	return displacement >= obBody*d.config.DisplacementMult
}

// createOrderBlockResult creates an OrderBlockResult from the detected components.
func (d *OrderBlockDetector) createOrderBlockResult(
	candles models.CandleSlice,
	obCandle models.Candle,
	obCandleIdx int,
	move *ImpulsiveMove,
	direction string,
	displacement, obRange float64,
	lastIdx int,
) OrderBlockResult {
	atrPeriod := d.config.ATRPeriod
	if atrPeriod <= 0 {
		atrPeriod = 14
	}
	atrMultiplier := d.config.ATRMultiplier
	if atrMultiplier <= 0 {
		atrMultiplier = 0.5
	}

	atrValues := CalculateATR(candles, atrPeriod)
	atr := 0.0
	if obCandleIdx < len(atrValues) {
		atr = atrValues[obCandleIdx]
	}

	candleRange := obCandle.High - obCandle.Low

	var zoneLow, zoneHigh float64

	if atr > 0 && candleRange > atr*atrMultiplier {
		zoneLow = obCandle.BodyLow()
		zoneHigh = obCandle.BodyHigh()
	} else {
		zoneLow = obCandle.Low
		zoneHigh = obCandle.High
	}

	return OrderBlockResult{
		CandleIdx:         obCandleIdx,
		Candle:            obCandle,
		High:              zoneHigh,
		Low:               zoneLow,
		Direction:         direction,
		Strength:          displacement / obRange,
		ImpulsiveCount:    move.Count,
		OppositeCount:     move.OppositeCount,
		Age:               lastIdx - obCandleIdx,
		ImpulsiveEndIdx:   move.EndIdx,
		ImpulsiveStartIdx: obCandleIdx,
	}
}
