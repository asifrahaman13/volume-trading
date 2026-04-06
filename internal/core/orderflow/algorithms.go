// Package orderflow provides algorithms for analyzing orderflow data.
package orderflow

import (
	"fmt"

	"github.com/asifr/quant-trading/internal/models"
)

// detectDeltaExhaustion detects delta exhaustion patterns.
// Delta exhaustion occurs when aggressive traders push hard but price stops responding.
//
// Bullish reversal (bottom):
//   - Price trending DOWN (lower lows)
//   - Delta strongly NEGATIVE (sellers aggressive)
//   - Price STOPS making new lows (stalls)
//   - Candle closes with small body or bullish
//
// Bearish reversal (top):
//   - Price trending UP (higher highs)
//   - Delta strongly POSITIVE (buyers aggressive)
//   - Price STOPS making new highs (stalls)
//   - Candle closes with small body or bearish
func (a *Analyzer) detectDeltaExhaustion(candles []models.FootprintCandle, atr float64, cfg DeltaExhaustionConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < 3 {
		a.log.Debug().
			Bool("enabled", cfg.Enabled).
			Int("candles", len(candles)).
			Msg("🔍 DeltaExhaustion: SKIP - disabled or not enough candles")
		return nil
	}

	// Ensure lookback is valid
	lookbackCount := cfg.LookbackCandles
	if lookbackCount <= 0 {
		lookbackCount = 5
	}
	if len(candles) < lookbackCount+1 {
		return nil
	}

	// Get the most recent candle (signal candle)
	current := candles[len(candles)-1]
	lookback := candles[len(candles)-lookbackCount-1 : len(candles)-1]

	if len(lookback) == 0 {
		return nil
	}

	// Calculate cumulative delta and price trend over lookback
	var cumulativeDelta float64
	var priceChange float64
	var lowestLow, highestHigh float64

	lowestLow = lookback[0].Low
	highestHigh = lookback[0].High

	for _, c := range lookback {
		cumulativeDelta += c.Delta
		if c.Low < lowestLow {
			lowestLow = c.Low
		}
		if c.High > highestHigh {
			highestHigh = c.High
		}
	}

	priceChange = lookback[len(lookback)-1].Close - lookback[0].Open

	// Calculate total volume for threshold
	var totalVolume float64
	for _, c := range lookback {
		totalVolume += c.TotalVolume()
	}

	// Check delta threshold (as percentage of total volume)
	deltaPercent := 0.0
	if totalVolume > 0 {
		deltaPercent = (cumulativeDelta / totalVolume) * 100
	}

	// Check for price stall (current candle range < ATR * multiplier)
	priceStall := current.Range() < atr*cfg.PriceStallATRMult

	// Check body ratio (small body = indecision)
	smallBody := current.BodyRatio() < cfg.BodyRatioMax

	// Log detailed analysis
	a.log.Debug().
		Float64("price_change", priceChange).
		Float64("delta_pct", deltaPercent).
		Float64("threshold", cfg.MinDeltaThresholdPct).
		Float64("current_low", current.Low).
		Float64("lowest_low", lowestLow).
		Float64("current_high", current.High).
		Float64("highest_high", highestHigh).
		Bool("price_stall", priceStall).
		Bool("small_body", smallBody).
		Float64("body_ratio", current.BodyRatio()).
		Float64("body_ratio_max", cfg.BodyRatioMax).
		Msg("🔍 DeltaExhaustion: analyzing")

	// Detect bullish exhaustion (sellers exhausted at bottom)
	if priceChange < 0 && // Price was going down
		deltaPercent < -cfg.MinDeltaThresholdPct && // Strong negative delta (sellers aggressive)
		current.Low > lowestLow && // Current candle didn't make new low
		(priceStall || smallBody) { // Price stalling

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoDeltaExhaustion,
			Description: fmt.Sprintf("Bullish delta exhaustion: delta=%.1f%%, sellers trapped", deltaPercent),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bearish exhaustion (buyers exhausted at top)
	if priceChange > 0 && // Price was going up
		deltaPercent > cfg.MinDeltaThresholdPct && // Strong positive delta (buyers aggressive)
		current.High < highestHigh && // Current candle didn't make new high
		(priceStall || smallBody) { // Price stalling

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoDeltaExhaustion,
			Description: fmt.Sprintf("Bearish delta exhaustion: delta=+%.1f%%, buyers trapped", deltaPercent),
			Timestamp:   current.Timestamp,
		}
	}

	// Log why it failed
	a.log.Debug().
		Bool("price_down", priceChange < 0).
		Bool("delta_negative_enough", deltaPercent < -cfg.MinDeltaThresholdPct).
		Bool("no_new_low", current.Low > lowestLow).
		Bool("price_up", priceChange > 0).
		Bool("delta_positive_enough", deltaPercent > cfg.MinDeltaThresholdPct).
		Bool("no_new_high", current.High < highestHigh).
		Bool("stall_or_small", priceStall || smallBody).
		Msg("🔍 DeltaExhaustion: NO MATCH")

	return nil
}

// DetectAbsorption detects absorption patterns.
// Absorption is one of the strongest reversal signals - large limit orders absorb aggressive market orders.
//
// Bearish absorption (at resistance):
//   - High buy volume (aggressive buyers)
//   - Delta POSITIVE (more buying)
//   - But candle closes BEARISH
//   - Large volume at the high of candle
//   - FOLLOW-THROUGH: subsequent candles move DOWN (if required)
//
// Bullish absorption (at support):
//   - High sell volume (aggressive sellers)
//   - Delta NEGATIVE (more selling)
//   - But candle closes BULLISH
//   - Large volume at the low of candle
//   - FOLLOW-THROUGH: subsequent candles move UP (if required)
func (a *Analyzer) detectAbsorption(candles []models.FootprintCandle, atr float64, cfg AbsorptionConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < 3 {
		a.log.Debug().
			Bool("enabled", cfg.Enabled).
			Int("candles", len(candles)).
			Msg("🔍 Absorption: SKIP - disabled or not enough candles")
		return nil
	}

	lookbackCount := cfg.LookbackCandles
	if lookbackCount <= 0 {
		lookbackCount = 5
	}
	if len(candles) < lookbackCount+1 {
		return nil
	}

	// If follow-through is required, we need to look at past candles (not current)
	// and check if subsequent candles confirmed the move
	followThroughCandles := cfg.FollowThroughCandles
	if followThroughCandles <= 0 {
		followThroughCandles = 2
	}

	// Determine which candle to analyze for absorption pattern
	// If follow-through required: analyze candle at (len-1-followThroughCandles) and check subsequent
	// If not required: analyze current candle (len-1)
	var absorptionIdx int
	if cfg.RequireFollowThrough {
		absorptionIdx = len(candles) - 1 - followThroughCandles
		if absorptionIdx < lookbackCount {
			a.log.Debug().
				Int("absorption_idx", absorptionIdx).
				Int("lookback", lookbackCount).
				Msg("🔍 Absorption: SKIP - not enough candles for follow-through check")
			return nil
		}
	} else {
		absorptionIdx = len(candles) - 1
	}

	current := candles[absorptionIdx]
	lookback := candles[absorptionIdx-lookbackCount : absorptionIdx]

	if len(lookback) < 2 {
		return nil
	}

	// Calculate average volume
	var avgVolume float64
	for _, c := range lookback {
		avgVolume += c.TotalVolume()
	}
	avgVolume /= float64(len(lookback))

	// Check for volume spike
	currentVolume := current.TotalVolume()
	volumeMult := currentVolume / avgVolume

	a.log.Debug().
		Float64("current_vol", currentVolume).
		Float64("avg_vol", avgVolume).
		Float64("vol_mult", volumeMult).
		Float64("min_vol_mult", cfg.MinVolumeMult).
		Float64("delta", current.Delta).
		Bool("is_bearish", current.IsBearish()).
		Bool("is_bullish", current.IsBullish()).
		Bool("require_follow_through", cfg.RequireFollowThrough).
		Int("absorption_idx", absorptionIdx).
		Msg("🔍 Absorption: analyzing")

	if currentVolume < avgVolume*cfg.MinVolumeMult {
		a.log.Debug().
			Float64("vol_mult", volumeMult).
			Float64("required", cfg.MinVolumeMult).
			Msg("🔍 Absorption: NO MATCH - not enough volume")
		return nil // Not enough volume
	}

	// Calculate volume at extremes
	highLevels := current.GetLevelsInRange(current.High-atr*0.1, current.High)
	lowLevels := current.GetLevelsInRange(current.Low, current.Low+atr*0.1)

	var volumeAtHigh, volumeAtLow float64
	for _, l := range highLevels {
		volumeAtHigh += l.TotalVolume()
	}
	for _, l := range lowLevels {
		volumeAtLow += l.TotalVolume()
	}

	highRatio := volumeAtHigh / currentVolume
	lowRatio := volumeAtLow / currentVolume

	a.log.Debug().
		Float64("vol_at_high", volumeAtHigh).
		Float64("vol_at_low", volumeAtLow).
		Float64("high_ratio", highRatio).
		Float64("low_ratio", lowRatio).
		Float64("min_absorption_ratio", cfg.MinAbsorptionRatio).
		Msg("🔍 Absorption: volume distribution")

	// Detect bearish absorption (at top)
	if current.Delta > 0 && // Positive delta (buyers aggressive)
		current.IsBearish() && // But closed bearish
		volumeAtHigh/currentVolume >= cfg.MinAbsorptionRatio { // Volume concentrated at high

		if cfg.OppositeCloseRequired && !current.IsBearish() {
			return nil
		}

		// Check follow-through if required
		if cfg.RequireFollowThrough {
			hasFollowThrough := checkFollowThrough(candles, absorptionIdx, models.OrderflowDirectionShort, followThroughCandles, cfg.FollowThroughATRMult, atr)
			if !hasFollowThrough {
				a.log.Debug().
					Int("absorption_idx", absorptionIdx).
					Int("follow_through_candles", followThroughCandles).
					Float64("follow_through_atr_mult", cfg.FollowThroughATRMult).
					Msg("🔍 Absorption: bearish pattern found but NO follow-through")
				return nil
			}
			a.log.Debug().Msg("🔍 Absorption: bearish pattern WITH follow-through confirmed")
		}

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoAbsorption,
			Description: fmt.Sprintf("Bearish absorption: %.0f%% vol at high, delta +%.1f, follow-through=%v", (volumeAtHigh/currentVolume)*100, current.Delta, cfg.RequireFollowThrough),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bullish absorption (at bottom)
	if current.Delta < 0 && // Negative delta (sellers aggressive)
		current.IsBullish() && // But closed bullish
		volumeAtLow/currentVolume >= cfg.MinAbsorptionRatio { // Volume concentrated at low

		if cfg.OppositeCloseRequired && !current.IsBullish() {
			return nil
		}

		// Check follow-through if required
		if cfg.RequireFollowThrough {
			hasFollowThrough := checkFollowThrough(candles, absorptionIdx, models.OrderflowDirectionLong, followThroughCandles, cfg.FollowThroughATRMult, atr)
			if !hasFollowThrough {
				a.log.Debug().
					Int("absorption_idx", absorptionIdx).
					Int("follow_through_candles", followThroughCandles).
					Float64("follow_through_atr_mult", cfg.FollowThroughATRMult).
					Msg("🔍 Absorption: bullish pattern found but NO follow-through")
				return nil
			}
			a.log.Debug().Msg("🔍 Absorption: bullish pattern WITH follow-through confirmed")
		}

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoAbsorption,
			Description: fmt.Sprintf("Bullish absorption: %.0f%% vol at low, delta %.1f, follow-through=%v", (volumeAtLow/currentVolume)*100, current.Delta, cfg.RequireFollowThrough),
			Timestamp:   current.Timestamp,
		}
	}

	a.log.Debug().
		Bool("delta_positive", current.Delta > 0).
		Bool("delta_negative", current.Delta < 0).
		Bool("is_bearish", current.IsBearish()).
		Bool("is_bullish", current.IsBullish()).
		Bool("high_ratio_ok", highRatio >= cfg.MinAbsorptionRatio).
		Bool("low_ratio_ok", lowRatio >= cfg.MinAbsorptionRatio).
		Msg("🔍 Absorption: NO MATCH")

	return nil
}

// DetectImbalanceFlip detects diagonal imbalance flip patterns at the liquidation zone.
// Uses professional footprint diagonal imbalance method:
// - Buy Imbalance: BuyVol[N] vs SellVol[N+1] (buyers overwhelming sellers above)
// - Sell Imbalance: SellVol[N] vs BuyVol[N-1] (sellers overwhelming buyers below)
//
// Bearish flip (at resistance zone):
//   - TREND: Multiple candles showing buy imbalances (buyers aggressive, pushing up)
//   - FLIP: Current candle shows DOMINANT sell imbalances (sellers stepping in)
//   - Delta confirms (negative delta for bearish flip)
//   - Sellers stepping in at resistance = reversal down
//
// Bullish flip (at support zone):
//   - TREND: Multiple candles showing sell imbalances (sellers aggressive, pushing down)
//   - FLIP: Current candle shows DOMINANT buy imbalances (buyers stepping in)
//   - Delta confirms (positive delta for bullish flip)
//   - Buyers stepping in at support = reversal up
func (a *Analyzer) detectImbalanceFlip(candles []models.FootprintCandle, cfg ImbalanceFlipConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles {
		a.log.Debug().
			Bool("enabled", cfg.Enabled).
			Int("candles", len(candles)).
			Int("required", cfg.LookbackCandles).
			Msg("🔍 ImbalanceFlip: SKIP - disabled or not enough candles")
		return nil
	}

	// Use configured lookback for trend analysis
	lookback := cfg.LookbackCandles
	if lookback < 4 {
		lookback = 4 // Minimum 4 candles: 3 for trend + 1 for flip
	}
	if lookback > len(candles) {
		lookback = len(candles)
	}

	// Get the candles we're analyzing
	analysisCandles := candles[len(candles)-lookback:]
	current := analysisCandles[len(analysisCandles)-1]
	trendCandles := analysisCandles[:len(analysisCandles)-1] // All except current

	// Minimum volume threshold for imbalance (avoid noise)
	// Use average volume across all candles for consistency
	var totalVol float64
	for _, c := range analysisCandles {
		totalVol += c.TotalVolume()
	}
	avgVol := totalVol / float64(len(analysisCandles))
	minVolume := avgVol * 0.01 // 1% of average candle volume

	// Count imbalances across TREND candles (establishes the trend direction)
	var trendBuyImb, trendSellImb int
	for _, c := range trendCandles {
		buyImb, sellImb := c.CountDiagonalImbalances(cfg.ImbalanceRatio, minVolume)
		trendBuyImb += buyImb
		trendSellImb += sellImb
	}

	// Count diagonal imbalances in current candle (the flip)
	currBuyImb, currSellImb := current.CountDiagonalImbalances(cfg.ImbalanceRatio, minVolume)

	// Calculate average imbalances per candle in trend
	avgTrendBuyImbPerCandle := float64(trendBuyImb) / float64(len(trendCandles))
	avgTrendSellImbPerCandle := float64(trendSellImb) / float64(len(trendCandles))

	// For a valid flip, current candle imbalances should be SIGNIFICANTLY higher than trend average
	// At least 2x the average per candle rate
	minFlipMultiplier := 1.5

	a.log.Debug().
		Int("trend_buy_imb", trendBuyImb).
		Int("trend_sell_imb", trendSellImb).
		Int("curr_buy_imb", currBuyImb).
		Int("curr_sell_imb", currSellImb).
		Float64("avg_trend_buy_per_candle", avgTrendBuyImbPerCandle).
		Float64("avg_trend_sell_per_candle", avgTrendSellImbPerCandle).
		Int("min_trend_imb", cfg.MinImbalancesTrend).
		Int("min_flip_imb", cfg.MinFlipImbalances).
		Float64("min_flip_multiplier", minFlipMultiplier).
		Float64("delta", current.Delta).
		Float64("imbalance_ratio", cfg.ImbalanceRatio).
		Msg("🔍 ImbalanceFlip: analyzing")

	// Detect bullish flip: trend had sell imbalances, now buy imbalances DOMINATE
	// Current buy imbalances must be significantly higher than trend average
	if trendSellImb >= cfg.MinImbalancesTrend &&
		trendSellImb > trendBuyImb && // Trend must be sell-dominated
		currBuyImb >= cfg.MinFlipImbalances &&
		currBuyImb > currSellImb && // Buy imbalances must dominate in flip
		float64(currBuyImb) >= avgTrendBuyImbPerCandle*minFlipMultiplier && // Must be 2x+ trend average
		current.Delta > 0 { // Delta must confirm

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoImbalanceFlip,
			Description: fmt.Sprintf("Bullish imbalance flip: %d sell over %d candles → %d buy (%.1fx avg, delta +%.0f)", trendSellImb, len(trendCandles), currBuyImb, float64(currBuyImb)/avgTrendBuyImbPerCandle, current.Delta),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bearish flip: trend had buy imbalances, now sell imbalances DOMINATE
	// Current sell imbalances must be significantly higher than trend average
	if trendBuyImb >= cfg.MinImbalancesTrend &&
		trendBuyImb > trendSellImb && // Trend must be buy-dominated
		currSellImb >= cfg.MinFlipImbalances &&
		currSellImb > currBuyImb && // Sell imbalances must dominate in flip
		float64(currSellImb) >= avgTrendSellImbPerCandle*minFlipMultiplier && // Must be 2x+ trend average
		current.Delta < 0 { // Delta must confirm

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoImbalanceFlip,
			Description: fmt.Sprintf("Bearish imbalance flip: %d buy over %d candles → %d sell (%.1fx avg, delta %.0f)", trendBuyImb, len(trendCandles), currSellImb, float64(currSellImb)/avgTrendSellImbPerCandle, current.Delta),
			Timestamp:   current.Timestamp,
		}
	}

	a.log.Debug().
		Bool("trend_sell_enough", trendSellImb >= cfg.MinImbalancesTrend).
		Bool("trend_sell_dominant", trendSellImb > trendBuyImb).
		Bool("curr_buy_enough", currBuyImb >= cfg.MinFlipImbalances).
		Bool("curr_buy_dominant", currBuyImb > currSellImb).
		Bool("curr_buy_vs_avg", float64(currBuyImb) >= avgTrendBuyImbPerCandle*minFlipMultiplier).
		Bool("delta_positive", current.Delta > 0).
		Bool("trend_buy_enough", trendBuyImb >= cfg.MinImbalancesTrend).
		Bool("trend_buy_dominant", trendBuyImb > trendSellImb).
		Bool("curr_sell_enough", currSellImb >= cfg.MinFlipImbalances).
		Bool("curr_sell_dominant", currSellImb > currBuyImb).
		Bool("curr_sell_vs_avg", float64(currSellImb) >= avgTrendSellImbPerCandle*minFlipMultiplier).
		Bool("delta_negative", current.Delta < 0).
		Msg("🔍 ImbalanceFlip: NO MATCH")

	return nil
}

// DetectVolumeSpikeNoProgress detects volume spike with no price progress.
// When there's a huge volume spike but price barely moves, it indicates absorption.
//
// Pattern:
//   - Huge volume (2x+ average)
//   - Small candle body
//   - Price doesn't progress
//   - Reversal imminent
func (a *Analyzer) detectVolumeSpikeNoProgress(candles []models.FootprintCandle, atr float64, cfg VolumeSpikeNoProgressConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < 3 {
		a.log.Debug().
			Bool("enabled", cfg.Enabled).
			Int("candles", len(candles)).
			Msg("🔍 VolumeSpikeNoProgress: SKIP - disabled or not enough candles")
		return nil
	}

	lookbackCount := cfg.LookbackCandles
	if lookbackCount <= 0 {
		lookbackCount = 5
	}
	if len(candles) < lookbackCount+1 {
		return nil
	}

	current := candles[len(candles)-1]
	lookback := candles[len(candles)-lookbackCount-1 : len(candles)-1]

	if len(lookback) == 0 {
		return nil
	}

	// Calculate average volume
	var avgVolume float64
	for _, c := range lookback {
		avgVolume += c.TotalVolume()
	}
	avgVolume /= float64(len(lookback))

	currentVolume := current.TotalVolume()
	volumeMult := currentVolume / avgVolume

	// Check for small body (no progress)
	bodySize := current.BodySize()
	candleRange := current.Range()
	bodyATRRatio := bodySize / atr
	rangeATRRatio := candleRange / atr

	a.log.Debug().
		Float64("current_vol", currentVolume).
		Float64("avg_vol", avgVolume).
		Float64("vol_mult", volumeMult).
		Float64("required_mult", cfg.VolumeSpikeMult).
		Float64("body_atr_ratio", bodyATRRatio).
		Float64("max_body_atr", cfg.MaxBodyATRRatio).
		Float64("range_atr_ratio", rangeATRRatio).
		Float64("max_range_atr", cfg.MaxRangeATRRatio).
		Float64("delta", current.Delta).
		Bool("is_bearish", current.IsBearish()).
		Bool("is_bullish", current.IsBullish()).
		Msg("🔍 VolumeSpikeNoProgress: analyzing")

	// Check for volume spike
	if currentVolume < avgVolume*cfg.VolumeSpikeMult {
		a.log.Debug().
			Float64("vol_mult", volumeMult).
			Float64("required", cfg.VolumeSpikeMult).
			Msg("🔍 VolumeSpikeNoProgress: NO MATCH - not a volume spike")
		return nil // Not a volume spike
	}

	if bodySize > atr*cfg.MaxBodyATRRatio {
		a.log.Debug().
			Float64("body_atr_ratio", bodyATRRatio).
			Float64("max", cfg.MaxBodyATRRatio).
			Msg("🔍 VolumeSpikeNoProgress: NO MATCH - body too large")
		return nil // Body too large
	}

	if candleRange > atr*cfg.MaxRangeATRRatio {
		a.log.Debug().
			Float64("range_atr_ratio", rangeATRRatio).
			Float64("max", cfg.MaxRangeATRRatio).
			Msg("🔍 VolumeSpikeNoProgress: NO MATCH - range too large")
		return nil // Range too large
	}

	// Determine direction based on candle close and delta
	// If delta positive but small/bearish candle = bearish reversal
	// If delta negative but small/bullish candle = bullish reversal
	if current.Delta > 0 && (current.IsBearish() || current.BodyRatio() < 0.3) {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoVolumeSpikeNoProgress,
			Description: fmt.Sprintf("Bearish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100),
			Timestamp:   current.Timestamp,
		}
	}

	if current.Delta < 0 && (current.IsBullish() || current.BodyRatio() < 0.3) {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoVolumeSpikeNoProgress,
			Description: fmt.Sprintf("Bullish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100),
			Timestamp:   current.Timestamp,
		}
	}

	a.log.Debug().
		Bool("delta_positive", current.Delta > 0).
		Bool("delta_negative", current.Delta < 0).
		Bool("is_bearish_or_small", current.IsBearish() || current.BodyRatio() < 0.3).
		Bool("is_bullish_or_small", current.IsBullish() || current.BodyRatio() < 0.3).
		Msg("🔍 VolumeSpikeNoProgress: NO MATCH - no clear direction")

	return nil // No clear signal
}

// DetectStackedImbalanceFailure detects stacked imbalance failure patterns.
// Stacked imbalances (3+ consecutive levels) are strong signals.
// When price fails to follow through, it's a powerful reversal signal.
//
// Bearish failure:
//   - Stacked BUY imbalances appear (bullish signal)
//   - Price does NOT go up
//   - Price goes DOWN instead
//   - Trapped buyers = reversal down
//
// Bullish failure:
//   - Stacked SELL imbalances appear (bearish signal)
//   - Price does NOT go down
//   - Price goes UP instead
//   - Trapped sellers = reversal up
func (a *Analyzer) detectStackedImbalanceFailure(candles []models.FootprintCandle, atr float64, cfg StackedImbalanceFailureConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < 3 {
		a.log.Debug().
			Bool("enabled", cfg.Enabled).
			Int("candles", len(candles)).
			Msg("🔍 StackedImbalanceFailure: SKIP - disabled or not enough candles")
		return nil
	}

	failureCandles := cfg.FailureCandles
	if failureCandles <= 0 {
		failureCandles = 2
	}
	if len(candles) < failureCandles+2 {
		return nil
	}

	// Look at the candle where stacked imbalances appeared
	signalCandle := candles[len(candles)-failureCandles-1]
	confirmationCandles := candles[len(candles)-failureCandles:]

	if len(confirmationCandles) == 0 {
		return nil
	}

	// Find stacked imbalances in signal candle with detailed counts
	stackedBuy, stackedSell, maxBuyStack, maxSellStack := findStackedImbalancesWithCounts(signalCandle, cfg.ImbalanceRatio, cfg.MinStackedLevels)

	a.log.Debug().
		Bool("stacked_buy", stackedBuy).
		Bool("stacked_sell", stackedSell).
		Int("max_buy_stack", maxBuyStack).
		Int("max_sell_stack", maxSellStack).
		Int("min_stacked_levels", cfg.MinStackedLevels).
		Float64("imbalance_ratio", cfg.ImbalanceRatio).
		Int("levels_count", len(signalCandle.Levels)).
		Msg("🔍 StackedImbalanceFailure: analyzing")

	if !stackedBuy && !stackedSell {
		a.log.Debug().
			Int("max_buy_stack", maxBuyStack).
			Int("max_sell_stack", maxSellStack).
			Int("required", cfg.MinStackedLevels).
			Msg("🔍 StackedImbalanceFailure: NO MATCH - no stacked imbalances found")
		return nil // No stacked imbalances
	}

	// Calculate price movement after stacked imbalances
	startPrice := signalCandle.Close
	var highestHigh, lowestLow float64 = confirmationCandles[0].High, confirmationCandles[0].Low
	lastClose := confirmationCandles[len(confirmationCandles)-1].Close

	for _, c := range confirmationCandles {
		if c.High > highestHigh {
			highestHigh = c.High
		}
		if c.Low < lowestLow {
			lowestLow = c.Low
		}
	}

	// Minimum price movement threshold
	minMoveATR := atr * cfg.FailureATRMult
	minMovePct := startPrice * 0.003 // At least 0.3% move
	minMove := minMoveATR
	if minMovePct > minMove {
		minMove = minMovePct
	}

	upMove := highestHigh - startPrice
	downMove := startPrice - lowestLow

	a.log.Debug().
		Float64("start_price", startPrice).
		Float64("highest_high", highestHigh).
		Float64("lowest_low", lowestLow).
		Float64("last_close", lastClose).
		Float64("up_move", upMove).
		Float64("down_move", downMove).
		Float64("min_move", minMove).
		Float64("failure_atr_mult", cfg.FailureATRMult).
		Bool("last_close_above_start", lastClose > startPrice).
		Bool("last_close_below_start", lastClose < startPrice).
		Msg("🔍 StackedImbalanceFailure: price movement")

	// Detect bullish failure (stacked SELL imbalances but price went UP)
	if stackedSell {
		if upMove > minMove && lastClose > startPrice {
			return &models.OrderflowSignal{
				Direction:   models.OrderflowDirectionLong,
				Algorithm:   models.AlgoStackedImbalanceFailure,
				Description: fmt.Sprintf("Bullish stacked imbalance failure: %d sell levels stacked (ratio %.1f), sellers trapped, price +%.4f (%.2f%%)", maxSellStack, cfg.ImbalanceRatio, upMove, (upMove/startPrice)*100),
				Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp,
			}
		}
		a.log.Debug().
			Bool("up_move_enough", upMove > minMove).
			Bool("close_above", lastClose > startPrice).
			Float64("up_move", upMove).
			Float64("min_move", minMove).
			Msg("🔍 StackedImbalanceFailure: stacked sell but no bullish failure")
	}

	// Detect bearish failure (stacked BUY imbalances but price went DOWN)
	if stackedBuy {
		if downMove > minMove && lastClose < startPrice {
			return &models.OrderflowSignal{
				Direction:   models.OrderflowDirectionShort,
				Algorithm:   models.AlgoStackedImbalanceFailure,
				Description: fmt.Sprintf("Bearish stacked imbalance failure: %d buy levels stacked (ratio %.1f), buyers trapped, price -%.4f (%.2f%%)", maxBuyStack, cfg.ImbalanceRatio, downMove, (downMove/startPrice)*100),
				Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp,
			}
		}
		a.log.Debug().
			Bool("down_move_enough", downMove > minMove).
			Bool("close_below", lastClose < startPrice).
			Float64("down_move", downMove).
			Float64("min_move", minMove).
			Msg("🔍 StackedImbalanceFailure: stacked buy but no bearish failure")
	}

	return nil
}

func findStackedImbalancesWithCounts(candle models.FootprintCandle, ratio float64, minLevels int) (stackedBuy, stackedSell bool, maxBuyStack, maxSellStack int) {
	if len(candle.Levels) < minLevels {
		return false, false, 0, 0
	}

	// Calculate average volume per level to identify high-volume imbalances
	var totalLevelVol float64
	for _, level := range candle.Levels {
		totalLevelVol += level.TotalVolume()
	}
	avgLevelVol := totalLevelVol / float64(len(candle.Levels))
	// Require imbalance levels to have at least 1.2x average volume (significant, not noise)
	minImbalanceVol := avgLevelVol * 1.2

	// Sort levels by price
	levels := make([]models.PriceLevel, len(candle.Levels))
	copy(levels, candle.Levels)

	// Check for consecutive buy imbalances WITH significant volume
	consecutiveBuy := 0
	consecutiveSell := 0

	for _, level := range levels {
		isBuy, isSell := level.IsImbalance(ratio)
		hasSignificantVol := level.TotalVolume() >= minImbalanceVol

		if isBuy && hasSignificantVol {
			consecutiveBuy++
			consecutiveSell = 0
			if consecutiveBuy > maxBuyStack {
				maxBuyStack = consecutiveBuy
			}
		} else if isSell && hasSignificantVol {
			consecutiveSell++
			consecutiveBuy = 0
			if consecutiveSell > maxSellStack {
				maxSellStack = consecutiveSell
			}
		} else {
			consecutiveBuy = 0
			consecutiveSell = 0
		}
	}

	return maxBuyStack >= minLevels, maxSellStack >= minLevels, maxBuyStack, maxSellStack
}

// DetectZoneImbalance detects imbalances at a liquidation zone that confirm HTF direction.
// This is the TEXTBOOK setup:
//   - HTF bearish + price at resistance zone + SELL imbalances appear → Confirm SHORT
//   - HTF bullish + price at support zone + BUY imbalances appear → Confirm LONG
//
// The algorithm checks the most recent candle(s) for imbalances in the expected direction.
// This is simpler and more direct than other algorithms - just checking if sellers/buyers
// are showing up at the zone as expected.
//
// Parameters:
//   - candles: Footprint candles (should be at/near the liquidation zone)
//   - expectedDirection: The direction we expect based on HTF + zone type
//   - cfg: Configuration for the algorithm
func (a *Analyzer) detectZoneImbalance(candles []models.FootprintCandle, expectedDirection models.OrderflowDirection, cfg ZoneImbalanceConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < 2 {
		a.log.Debug().
			Bool("enabled", cfg.Enabled).
			Int("candles", len(candles)).
			Msg("🔍 ZoneImbalance: SKIP - disabled or not enough candles")
		return nil
	}

	lookbackCount := cfg.LookbackCandles
	if lookbackCount <= 0 {
		lookbackCount = 3
	}
	if len(candles) < lookbackCount {
		lookbackCount = len(candles)
	}

	// Analyze the most recent N candles at the zone
	recentCandles := candles[len(candles)-lookbackCount:]

	if len(recentCandles) == 0 {
		return nil
	}

	// Calculate average volume for minimum threshold
	var totalVol float64
	for _, c := range candles {
		totalVol += c.TotalVolume()
	}
	avgVol := totalVol / float64(len(candles))
	minVolume := avgVol * 0.01 // 1% of average candle volume

	// Count imbalances across recent candles
	var totalBuyImb, totalSellImb int
	for _, c := range recentCandles {
		buyImb, sellImb := c.CountDiagonalImbalances(cfg.ImbalanceRatio, minVolume)
		totalBuyImb += buyImb
		totalSellImb += sellImb
	}

	// Also check delta direction of the most recent candle
	currentCandle := candles[len(candles)-1]
	currentDelta := currentCandle.Delta

	a.log.Debug().
		Int("total_buy_imb", totalBuyImb).
		Int("total_sell_imb", totalSellImb).
		Int("min_imbalances", cfg.MinImbalances).
		Float64("current_delta", currentDelta).
		Str("expected_direction", expectedDirection.String()).
		Float64("imbalance_ratio", cfg.ImbalanceRatio).
		Int("lookback_candles", cfg.LookbackCandles).
		Msg("🔍 ZoneImbalance: analyzing")

	// For SHORT confirmation: need sell imbalances to dominate
	if expectedDirection == models.OrderflowDirectionShort {
		if totalSellImb >= cfg.MinImbalances && totalSellImb > totalBuyImb {
			// Optional: also check delta is negative for extra confirmation
			deltaConfirms := !cfg.RequireDeltaConfirmation || currentDelta < 0

			if deltaConfirms {
				return &models.OrderflowSignal{
					Direction:   models.OrderflowDirectionShort,
					Algorithm:   models.AlgoZoneImbalance,
					Description: fmt.Sprintf("Zone imbalance confirms SHORT: %d sell vs %d buy imbalances (delta %.0f)", totalSellImb, totalBuyImb, currentDelta),
					Timestamp:   currentCandle.Timestamp,
				}
			}
			a.log.Debug().
				Float64("delta", currentDelta).
				Bool("require_delta", cfg.RequireDeltaConfirmation).
				Msg("🔍 ZoneImbalance: sell imbalances found but delta doesn't confirm")
		}
		a.log.Debug().
			Bool("sell_enough", totalSellImb >= cfg.MinImbalances).
			Bool("sell_dominant", totalSellImb > totalBuyImb).
			Msg("🔍 ZoneImbalance: NO SHORT confirmation")
	}

	// For LONG confirmation: need buy imbalances to dominate
	if expectedDirection == models.OrderflowDirectionLong {
		if totalBuyImb >= cfg.MinImbalances && totalBuyImb > totalSellImb {
			// Optional: also check delta is positive for extra confirmation
			deltaConfirms := !cfg.RequireDeltaConfirmation || currentDelta > 0

			if deltaConfirms {
				return &models.OrderflowSignal{
					Direction:   models.OrderflowDirectionLong,
					Algorithm:   models.AlgoZoneImbalance,
					Description: fmt.Sprintf("Zone imbalance confirms LONG: %d buy vs %d sell imbalances (delta +%.0f)", totalBuyImb, totalSellImb, currentDelta),
					Timestamp:   currentCandle.Timestamp,
				}
			}
			a.log.Debug().
				Float64("delta", currentDelta).
				Bool("require_delta", cfg.RequireDeltaConfirmation).
				Msg("🔍 ZoneImbalance: buy imbalances found but delta doesn't confirm")
		}
		a.log.Debug().
			Bool("buy_enough", totalBuyImb >= cfg.MinImbalances).
			Bool("buy_dominant", totalBuyImb > totalSellImb).
			Msg("🔍 ZoneImbalance: NO LONG confirmation")
	}

	return nil
}

// checkFollowThrough checks if there's an impulsive move in the expected direction
// after a reaction pattern. Returns true if follow-through is confirmed.
// direction: OrderflowDirection (Long or Short)
// reactionIdx: index of the candle where reaction was detected
// candles: all candles
// followThroughCandles: number of candles to check after reaction
// followThroughATRMult: minimum move as ATR multiple
// atr: current ATR value
func checkFollowThrough(candles []models.FootprintCandle, reactionIdx int, direction models.OrderflowDirection, followThroughCandles int, followThroughATRMult float64, atr float64) bool {
	if followThroughCandles <= 0 {
		followThroughCandles = 2
	}
	if followThroughATRMult <= 0 {
		followThroughATRMult = 0.3
	}

	// Need at least followThroughCandles after the reaction
	if reactionIdx+followThroughCandles >= len(candles) {
		return false // Not enough candles yet to confirm follow-through
	}

	reactionCandle := candles[reactionIdx]
	minMove := atr * followThroughATRMult

	// Check candles after the reaction
	for i := 1; i <= followThroughCandles; i++ {
		checkCandle := candles[reactionIdx+i]

		if direction == models.OrderflowDirectionLong {
			// For LONG: need price to move UP from reaction candle
			// Check if any subsequent candle closed higher by at least minMove
			if checkCandle.Close > reactionCandle.Close+minMove {
				return true
			}
		} else {
			// For SHORT: need price to move DOWN from reaction candle
			// Check if any subsequent candle closed lower by at least minMove
			if checkCandle.Close < reactionCandle.Close-minMove {
				return true
			}
		}
	}

	return false
}
