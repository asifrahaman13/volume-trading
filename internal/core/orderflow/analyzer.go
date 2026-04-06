// Package orderflow provides algorithms for analyzing orderflow data.
// These algorithms detect reversal patterns based on buy/sell volume at each price level.
package orderflow

import (
	"context"
	"fmt"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// Analyzer runs all orderflow algorithms and combines signals.
type Analyzer struct {
	cfg      Config
	provider interfaces.OrderflowDataProvider
	log      *logger.Logger
}

// NewAnalyzer creates a new orderflow analyzer with the given config.
func NewAnalyzer(cfg Config, log *logger.Logger) *Analyzer {
	return &Analyzer{cfg: cfg, log: log}
}

// NewAnalyzerWithProvider creates a new orderflow analyzer with a custom data provider.
func NewAnalyzerWithProvider(cfg Config, provider interfaces.OrderflowDataProvider, log *logger.Logger) *Analyzer {
	return &Analyzer{
		cfg:      cfg,
		provider: provider,
		log:      log,
	}
}

// SetProvider sets the orderflow data provider.
func (a *Analyzer) SetProvider(provider interfaces.OrderflowDataProvider) {
	a.provider = provider
}

// CheckBanStatus checks if the provider is currently banned by Binance.
// Returns nil if not banned, error if banned or no provider configured.
func (a *Analyzer) CheckBanStatus(ctx context.Context) error {
	if a.provider == nil {
		return fmt.Errorf("no orderflow data provider configured")
	}
	return a.provider.CheckBanStatus(ctx)
}

// FetchFootprintCandles fetches footprint candles using the configured provider.
// If no provider is set, returns an error.
func (a *Analyzer) FetchFootprintCandles(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) ([]models.FootprintCandle, error) {
	if a.provider == nil {
		return nil, fmt.Errorf("no orderflow data provider configured")
	}
	return a.provider.FetchFootprintCandles(ctx, symbol, timeframe, limit, endTime)
}

// AnalyzeWithContext runs orderflow analysis with zone context.
// This is the CORRECT way to use orderflow - as CONFIRMATION of HTF direction at a zone.
//
// Parameters:
//   - candles: Footprint candles to analyze
//   - atr: Average True Range for volatility-based thresholds
//   - expectedDirection: The direction we EXPECT based on HTF + zone type
//   - At RESISTANCE zone with BEARISH HTF → expect SHORT confirmation
//   - At SUPPORT zone with BULLISH HTF → expect LONG confirmation
//   - zoneType: "resistance" or "support"
//
// The algorithms will look for orderflow patterns that CONFIRM the expected direction.
// If orderflow contradicts the expected direction, no signal is returned.
func (a *Analyzer) AnalyzeWithContext(candles []models.FootprintCandle, atr float64, expectedDirection models.OrderflowDirection, zoneType string) *models.CombinedOrderflowSignal {
	if !a.cfg.Enabled || len(candles) < 2 {
		return nil
	}

	var confirmations []models.OrderflowSignal

	// Get timestamps for max age check (last 2 candles)
	prevCandle := candles[len(candles)-2]
	minValidTime := prevCandle.Timestamp

	// Helper to check if signal is recent enough
	isRecentSignal := func(sig *models.OrderflowSignal) bool {
		return sig != nil && !sig.Timestamp.Before(minValidTime)
	}

	// Helper to check if signal confirms expected direction
	confirmsDirection := func(sig *models.OrderflowSignal) bool {
		if sig == nil {
			return false
		}
		return sig.Direction == expectedDirection
	}

	// Run algorithms and collect ONLY signals that confirm expected direction

	// 1. Delta Exhaustion - trapped traders at the zone
	if sig := a.detectDeltaExhaustion(candles, atr, a.cfg.DeltaExhaustion); isRecentSignal(sig) && confirmsDirection(sig) {
		confirmations = append(confirmations, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("expected", expectedDirection.String()).
			Str("zone_type", zoneType).
			Str("description", sig.Description).
			Msg("✅ Orderflow CONFIRMS expected direction")
	}

	// 2. Absorption - limit orders absorbing aggressive orders
	if sig := a.detectAbsorption(candles, atr, a.cfg.Absorption); isRecentSignal(sig) && confirmsDirection(sig) {
		confirmations = append(confirmations, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("expected", expectedDirection.String()).
			Str("zone_type", zoneType).
			Str("description", sig.Description).
			Msg("✅ Orderflow CONFIRMS expected direction")
	}

	// 3. Imbalance Flip - imbalances switching direction
	if sig := a.detectImbalanceFlip(candles, a.cfg.ImbalanceFlip); isRecentSignal(sig) && confirmsDirection(sig) {
		confirmations = append(confirmations, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("expected", expectedDirection.String()).
			Str("zone_type", zoneType).
			Str("description", sig.Description).
			Msg("✅ Orderflow CONFIRMS expected direction")
	}

	// 4. Volume Spike No Progress - absorption via volume
	if sig := a.detectVolumeSpikeNoProgress(candles, atr, a.cfg.VolumeSpikeNoProgress); isRecentSignal(sig) && confirmsDirection(sig) {
		confirmations = append(confirmations, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("expected", expectedDirection.String()).
			Str("zone_type", zoneType).
			Str("description", sig.Description).
			Msg("✅ Orderflow CONFIRMS expected direction")
	}

	// 5. Stacked Imbalance Failure - trapped traders
	if sig := a.detectStackedImbalanceFailure(candles, atr, a.cfg.StackedImbalanceFailure); isRecentSignal(sig) && confirmsDirection(sig) {
		confirmations = append(confirmations, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("expected", expectedDirection.String()).
			Str("zone_type", zoneType).
			Str("description", sig.Description).
			Msg("✅ Orderflow CONFIRMS expected direction")
	}

	// 6. Zone Imbalance - TEXTBOOK setup: imbalances at zone confirming HTF direction
	if sig := a.detectZoneImbalance(candles, expectedDirection, a.cfg.ZoneImbalance); sig != nil && confirmsDirection(sig) {
		confirmations = append(confirmations, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("expected", expectedDirection.String()).
			Str("zone_type", zoneType).
			Str("description", sig.Description).
			Msg("✅ Orderflow CONFIRMS expected direction (TEXTBOOK)")
	}

	// No confirmations found
	if len(confirmations) == 0 {
		return &models.CombinedOrderflowSignal{
			Direction:    models.OrderflowDirectionNone,
			TotalScore:   0,
			Signals:      nil,
			IsValid:      false,
			Confirmation: fmt.Sprintf("No orderflow confirmation for %s at %s zone", expectedDirection.String(), zoneType),
		}
	}

	// Build confirmation message
	var algoNames []string
	for _, sig := range confirmations {
		algoNames = append(algoNames, string(sig.Algorithm))
	}

	return &models.CombinedOrderflowSignal{
		Direction:    expectedDirection,
		TotalScore:   float64(len(confirmations)),
		Signals:      confirmations,
		IsValid:      true,
		Confirmation: fmt.Sprintf("%s confirmed by %d pattern(s) at %s zone", expectedDirection.String(), len(confirmations), zoneType),
	}
}

// Analyze runs all enabled algorithms and returns a combined signal.
// DEPRECATED: Use AnalyzeWithContext instead for proper confirmation-based analysis.
// This method is kept for backward compatibility but generates independent signals.
func (a *Analyzer) Analyze(candles []models.FootprintCandle, atr float64) *models.CombinedOrderflowSignal {
	if !a.cfg.Enabled || len(candles) < 2 {
		return nil
	}

	var signals []models.OrderflowSignal

	// Get timestamps for max age check (last 2 candles)
	currentCandle := candles[len(candles)-1]
	prevCandle := candles[len(candles)-2]
	minValidTime := prevCandle.Timestamp // Pattern must be on current or previous candle

	// Helper to check if signal is recent enough (max 2 candles old)
	isRecentSignal := func(sig *models.OrderflowSignal) bool {
		if sig == nil {
			return false
		}
		// Signal timestamp must be >= previous candle's timestamp
		return !sig.Timestamp.Before(minValidTime)
	}

	// Run each algorithm - only accept signals from last 2 candles
	if sig := a.detectDeltaExhaustion(candles, atr, a.cfg.DeltaExhaustion); isRecentSignal(sig) {
		signals = append(signals, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := a.detectAbsorption(candles, atr, a.cfg.Absorption); isRecentSignal(sig) {
		signals = append(signals, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := a.detectImbalanceFlip(candles, a.cfg.ImbalanceFlip); isRecentSignal(sig) {
		signals = append(signals, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := a.detectVolumeSpikeNoProgress(candles, atr, a.cfg.VolumeSpikeNoProgress); isRecentSignal(sig) {
		signals = append(signals, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := a.detectStackedImbalanceFailure(candles, atr, a.cfg.StackedImbalanceFailure); isRecentSignal(sig) {
		signals = append(signals, *sig)
		a.log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if len(signals) == 0 {
		return &models.CombinedOrderflowSignal{
			Direction:    models.OrderflowDirectionNone,
			TotalScore:   0,
			Signals:      nil,
			IsValid:      false,
			Confirmation: "No orderflow patterns detected",
		}
	}

	// Combine signals - any pattern found = valid signal
	return a.combineSignals(signals)
}

// combineSignals combines multiple signals into a single result.
// No scoring - if any signal matches a direction, that direction is valid.
func (a *Analyzer) combineSignals(signals []models.OrderflowSignal) *models.CombinedOrderflowSignal {
	// Count signals by direction
	var longSignals []models.OrderflowSignal
	var shortSignals []models.OrderflowSignal

	for _, sig := range signals {
		switch sig.Direction {
		case models.OrderflowDirectionLong:
			longSignals = append(longSignals, sig)
		case models.OrderflowDirectionShort:
			shortSignals = append(shortSignals, sig)
		}
	}

	// Determine direction based on which has more signals
	// If tied, use the first signal's direction
	var direction models.OrderflowDirection
	var confirmation string

	if len(longSignals) > len(shortSignals) {
		direction = models.OrderflowDirectionLong
		confirmation = fmt.Sprintf("LONG: %d pattern(s) detected", len(longSignals))
	} else if len(shortSignals) > len(longSignals) {
		direction = models.OrderflowDirectionShort
		confirmation = fmt.Sprintf("SHORT: %d pattern(s) detected", len(shortSignals))
	} else if len(longSignals) > 0 {
		// Tied - use first signal
		direction = models.OrderflowDirectionLong
		confirmation = fmt.Sprintf("LONG: %d pattern(s) detected", len(longSignals))
	} else if len(shortSignals) > 0 {
		direction = models.OrderflowDirectionShort
		confirmation = fmt.Sprintf("SHORT: %d pattern(s) detected", len(shortSignals))
	} else {
		direction = models.OrderflowDirectionNone
		confirmation = "No directional patterns"
	}

	return &models.CombinedOrderflowSignal{
		Direction:    direction,
		TotalScore:   float64(len(signals)), // Just count of patterns for logging
		Signals:      signals,
		IsValid:      direction != models.OrderflowDirectionNone,
		Confirmation: confirmation,
	}
}

// AnalyzeWithDirection checks if orderflow confirms the expected direction at a zone.
// This is the proper confirmation-based approach:
//   - At RESISTANCE zone with BEARISH HTF → look for SHORT confirmation
//   - At SUPPORT zone with BULLISH HTF → look for LONG confirmation
//
// Pattern is only valid if orderflow CONFIRMS the expected direction.
func (a *Analyzer) AnalyzeWithDirection(candles []models.FootprintCandle, atr float64, expectedDirection models.OrderflowDirection, zoneType string) *models.CombinedOrderflowSignal {
	// Use the new context-aware analysis
	return a.AnalyzeWithContext(candles, atr, expectedDirection, zoneType)
}

// CalculateATR calculates ATR from footprint candles.
func CalculateATR(candles []models.FootprintCandle, period int) float64 {
	if len(candles) < period {
		period = len(candles)
	}
	if period == 0 {
		return 0
	}

	var sum float64
	for i := len(candles) - period; i < len(candles); i++ {
		c := candles[i]
		tr := c.High - c.Low
		if i > 0 {
			prevClose := candles[i-1].Close
			highLowTR := c.High - c.Low
			highPrevTR := c.High - prevClose
			if highPrevTR < 0 {
				highPrevTR = -highPrevTR
			}
			lowPrevTR := c.Low - prevClose
			if lowPrevTR < 0 {
				lowPrevTR = -lowPrevTR
			}
			tr = highLowTR
			if highPrevTR > tr {
				tr = highPrevTR
			}
			if lowPrevTR > tr {
				tr = lowPrevTR
			}
		}
		sum += tr
	}

	return sum / float64(period)
}
