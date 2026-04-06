// Package orderflow provides real-time orderflow analysis using WebSocket data.
package orderflow

import (
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// StreamingAnalyzer analyzes orderflow in real-time from WebSocket trades.
type StreamingAnalyzer struct {
	cfg       Config
	wsManager *exchange.BinanceWSManager
	analyzer  *Analyzer

	// Per-symbol analyzers
	analyzers map[string]*SymbolAnalyzer
	mu        sync.RWMutex

	// Signal output
	onSignal func(symbol string, signal *models.CombinedOrderflowSignal)

	// Candle timeframe
	candleTimeframe time.Duration
}

// SymbolAnalyzer maintains state for a single symbol's orderflow analysis.
type SymbolAnalyzer struct {
	Symbol      string
	VPLevelType string
	analyzer    *Analyzer

	// Current candle being built
	currentCandle *models.FootprintCandle
	candleStart   time.Time

	// Completed candles (rolling window)
	candles    []models.FootprintCandle
	maxCandles int

	// Trade accumulator for current candle
	trades []exchange.WSAggTrade

	// State for pattern detection
	lastDelta         float64
	lastVolume        float64
	consecutiveDeltas []float64

	mu sync.Mutex
}

// NewStreamingAnalyzer creates a new streaming orderflow analyzer.
func NewStreamingAnalyzer(cfg Config, wsManager *exchange.BinanceWSManager, candleTimeframe time.Duration, log *logger.Logger) *StreamingAnalyzer {
	if candleTimeframe <= 0 {
		candleTimeframe = time.Minute // Default 1m candles
	}

	sa := &StreamingAnalyzer{
		cfg:             cfg,
		wsManager:       wsManager,
		analyzer:        NewAnalyzer(cfg, log),
		analyzers:       make(map[string]*SymbolAnalyzer),
		candleTimeframe: candleTimeframe,
	}

	// Set trade handler
	wsManager.SetTradeHandler(sa.handleTrade)

	return sa
}

// SetSignalHandler sets the callback for orderflow signals.
func (sa *StreamingAnalyzer) SetSignalHandler(handler func(symbol string, signal *models.CombinedOrderflowSignal)) {
	sa.onSignal = handler
}

// AddSymbol starts analyzing a symbol.
func (sa *StreamingAnalyzer) AddSymbol(symbol, vpLevelType string) {
	sa.mu.Lock()
	defer sa.mu.Unlock()

	if _, exists := sa.analyzers[symbol]; exists {
		// Update VP level type
		sa.analyzers[symbol].VPLevelType = vpLevelType
		return
	}

	sa.analyzers[symbol] = &SymbolAnalyzer{
		Symbol:      symbol,
		VPLevelType: vpLevelType,
		analyzer:    sa.analyzer,
		maxCandles:  sa.cfg.LookbackCandles,
		candles:     make([]models.FootprintCandle, 0, sa.cfg.LookbackCandles),
	}
}

// RemoveSymbol stops analyzing a symbol.
func (sa *StreamingAnalyzer) RemoveSymbol(symbol string) {
	sa.mu.Lock()
	defer sa.mu.Unlock()

	delete(sa.analyzers, symbol)
	sa.analyzer.log.Debug().Str("symbol", symbol).Msg("Removed symbol from streaming analyzer")
}

// GetCandles returns the current candles for a symbol.
func (sa *StreamingAnalyzer) GetCandles(symbol string) []models.FootprintCandle {
	sa.mu.RLock()
	analyzer, exists := sa.analyzers[symbol]
	sa.mu.RUnlock()

	if !exists {
		return nil
	}

	analyzer.mu.Lock()
	defer analyzer.mu.Unlock()

	result := make([]models.FootprintCandle, len(analyzer.candles))
	copy(result, analyzer.candles)
	return result
}

// handleTrade processes an incoming trade from WebSocket.
func (sa *StreamingAnalyzer) handleTrade(symbol string, trade *exchange.WSAggTrade) {
	sa.mu.RLock()
	analyzer, exists := sa.analyzers[symbol]
	sa.mu.RUnlock()

	if !exists {
		return
	}

	analyzer.mu.Lock()
	defer analyzer.mu.Unlock()

	// Initialize candle if needed
	if analyzer.currentCandle == nil {
		analyzer.startNewCandle(trade.Timestamp, sa.candleTimeframe)
	}

	// Check if we need to close current candle and start new one
	candleEnd := analyzer.candleStart.Add(sa.candleTimeframe)
	if trade.Timestamp.After(candleEnd) || trade.Timestamp.Equal(candleEnd) {
		// Close current candle
		sa.closeCandle(analyzer)

		// Start new candle
		analyzer.startNewCandle(trade.Timestamp, sa.candleTimeframe)
	}

	// Add trade to current candle
	analyzer.addTrade(trade)
}

// closeCandle finalizes the current candle and runs pattern detection.
func (sa *StreamingAnalyzer) closeCandle(analyzer *SymbolAnalyzer) {
	if analyzer.currentCandle == nil {
		return
	}

	// Finalize candle
	candle := *analyzer.currentCandle
	candle.Delta = candle.BuyVolume - candle.SellVolume

	// Add to candles list
	analyzer.candles = append(analyzer.candles, candle)
	if len(analyzer.candles) > analyzer.maxCandles {
		analyzer.candles = analyzer.candles[1:]
	}

	// Update state for pattern detection
	analyzer.consecutiveDeltas = append(analyzer.consecutiveDeltas, candle.Delta)
	if len(analyzer.consecutiveDeltas) > 5 {
		analyzer.consecutiveDeltas = analyzer.consecutiveDeltas[1:]
	}

	// Run pattern detection if we have enough candles
	if len(analyzer.candles) >= 3 {
		sa.detectPatterns(analyzer)
	}

	// Clear current candle
	analyzer.currentCandle = nil
	analyzer.trades = nil

	sa.analyzer.log.Debug().
		Str("symbol", analyzer.Symbol).
		Float64("open", candle.Open).
		Float64("close", candle.Close).
		Float64("delta", candle.Delta).
		Float64("volume", candle.TotalVolume()).
		Int("candles", len(analyzer.candles)).
		Msg("📊 Candle closed")
}

// startNewCandle initializes a new candle.
func (analyzer *SymbolAnalyzer) startNewCandle(tradeTime time.Time, timeframe time.Duration) {
	// Align to timeframe boundary
	candleStart := tradeTime.Truncate(timeframe)

	analyzer.candleStart = candleStart
	analyzer.currentCandle = &models.FootprintCandle{
		Timestamp: candleStart,
	}
	analyzer.trades = make([]exchange.WSAggTrade, 0, 100)
}

// addTrade adds a trade to the current candle.
func (analyzer *SymbolAnalyzer) addTrade(trade *exchange.WSAggTrade) {
	if analyzer.currentCandle == nil {
		return
	}

	c := analyzer.currentCandle

	// Update OHLC
	if c.Open == 0 {
		c.Open = trade.Price
		c.High = trade.Price
		c.Low = trade.Price
	}
	if trade.Price > c.High {
		c.High = trade.Price
	}
	if trade.Price < c.Low {
		c.Low = trade.Price
	}
	c.Close = trade.Price

	// Update volume (FootprintCandle uses BuyVolume/SellVolume, not Volume)
	if trade.IsBuyerMaker {
		// Buyer is maker = sell aggressor
		c.SellVolume += trade.Quantity
	} else {
		// Seller is maker = buy aggressor
		c.BuyVolume += trade.Quantity
	}

	// Track trade
	analyzer.trades = append(analyzer.trades, *trade)
}

// detectPatterns runs all pattern detection algorithms on the current candles.
func (sa *StreamingAnalyzer) detectPatterns(symbolAnalyzer *SymbolAnalyzer) {
	if len(symbolAnalyzer.candles) < 3 {
		return
	}

	// Calculate ATR for thresholds
	atr := sa.calculateATR(symbolAnalyzer.candles)

	var signals []models.OrderflowSignal

	// Get candles for analysis
	candles := symbolAnalyzer.candles
	currentCandle := candles[len(candles)-1]

	// 1. Delta Exhaustion
	if sa.cfg.DeltaExhaustion.Enabled {
		if sig := sa.analyzer.detectDeltaExhaustion(candles, atr, sa.cfg.DeltaExhaustion); sig != nil {
			signals = append(signals, *sig)
		}
	}

	// 2. Absorption
	if sa.cfg.Absorption.Enabled {
		if sig := sa.analyzer.detectAbsorption(candles, atr, sa.cfg.Absorption); sig != nil {
			signals = append(signals, *sig)
		}
	}

	// 3. Imbalance Flip (no ATR parameter)
	if sa.cfg.ImbalanceFlip.Enabled {
		if sig := sa.analyzer.detectImbalanceFlip(candles, sa.cfg.ImbalanceFlip); sig != nil {
			signals = append(signals, *sig)
		}
	}

	// 4. Volume Spike No Progress
	if sa.cfg.VolumeSpikeNoProgress.Enabled {
		if sig := sa.analyzer.detectVolumeSpikeNoProgress(candles, atr, sa.cfg.VolumeSpikeNoProgress); sig != nil {
			signals = append(signals, *sig)
		}
	}

	// 5. Stacked Imbalance Failure
	if sa.cfg.StackedImbalanceFailure.Enabled {
		if sig := sa.analyzer.detectStackedImbalanceFailure(candles, atr, sa.cfg.StackedImbalanceFailure); sig != nil {
			signals = append(signals, *sig)
		}
	}

	// Need at least one signal
	if len(signals) == 0 {
		return
	}

	// Determine direction from signals
	direction := sa.determineDirection(signals)
	if direction == models.OrderflowDirectionNone {
		return
	}

	// CRITICAL: Check if current candle confirms the direction
	if !sa.isConfirmationCandle(currentCandle, direction) {
		sa.analyzer.log.Debug().
			Str("symbol", symbolAnalyzer.Symbol).
			Str("direction", direction.String()).
			Int("signals", len(signals)).
			Msg("⏳ Orderflow pattern detected but waiting for price confirmation")
		return
	}

	// Validate direction against VP level
	if symbolAnalyzer.VPLevelType != "" && !sa.validateDirectionWithVPLevel(symbolAnalyzer.VPLevelType) {
		sa.analyzer.log.Debug().
			Str("symbol", symbolAnalyzer.Symbol).
			Str("direction", direction.String()).
			Str("vp_level", symbolAnalyzer.VPLevelType).
			Msg("❌ Direction doesn't match VP level context")
		return
	}

	// Build combined signal
	combined := &models.CombinedOrderflowSignal{
		Direction:    direction,
		TotalScore:   float64(len(signals)),
		IsValid:      true,
		Signals:      signals,
		Confirmation: "price_action",
	}

	sa.analyzer.log.Info().
		Str("symbol", symbolAnalyzer.Symbol).
		Str("direction", combined.Direction.String()).
		Float64("score", combined.TotalScore).
		Int("signals", len(combined.Signals)).
		Str("vp_level", symbolAnalyzer.VPLevelType).
		Bool("confirmed", true).
		Msg("🎯 CONFIRMED orderflow signal!")

	if sa.onSignal != nil {
		sa.onSignal(symbolAnalyzer.Symbol, combined)
	}
}

// determineDirection determines the overall direction from signals.
func (sa *StreamingAnalyzer) determineDirection(signals []models.OrderflowSignal) models.OrderflowDirection {
	longCount := 0
	shortCount := 0

	for _, sig := range signals {
		switch sig.Direction {
		case models.OrderflowDirectionLong:
			longCount++
		case models.OrderflowDirectionShort:
			shortCount++
		}
	}

	if longCount > shortCount {
		return models.OrderflowDirectionLong
	} else if shortCount > longCount {
		return models.OrderflowDirectionShort
	}
	return models.OrderflowDirectionNone
}

// isConfirmationCandle checks if the current candle confirms the signal direction.
// For a valid confirmation:
// - LONG: Bullish candle with lower wick (rejection of lows), positive delta
// - SHORT: Bearish candle with upper wick (rejection of highs), negative delta
func (sa *StreamingAnalyzer) isConfirmationCandle(candle models.FootprintCandle, direction models.OrderflowDirection) bool {
	bodySize := candle.Close - candle.Open
	totalRange := candle.High - candle.Low

	if totalRange == 0 {
		return false
	}

	// Calculate wicks
	upperWick := candle.High - max(candle.Open, candle.Close)
	lowerWick := min(candle.Open, candle.Close) - candle.Low

	// Body ratio - how much of the candle is body vs wicks
	absBody := abs(bodySize)
	bodyRatio := absBody / totalRange

	if direction == models.OrderflowDirectionLong {
		// For LONG confirmation:
		// 1. Candle should be bullish (close > open) OR have significant lower wick
		// 2. Delta should be positive (more buying)
		// 3. Lower wick shows rejection of lower prices

		isBullish := bodySize > 0
		hasLowerWick := lowerWick > absBody*0.3 // Lower wick at least 30% of body
		hasPositiveDelta := candle.Delta > 0

		// Strong confirmation: bullish candle with positive delta
		if isBullish && hasPositiveDelta {
			return true
		}

		// Rejection confirmation: significant lower wick with positive delta
		if hasLowerWick && hasPositiveDelta && lowerWick > upperWick {
			return true
		}

		// Hammer/pin bar: small body, large lower wick
		if bodyRatio < 0.4 && lowerWick > upperWick*2 && hasPositiveDelta {
			return true
		}

		return false
	}

	// For SHORT confirmation:
	// 1. Candle should be bearish (close < open) OR have significant upper wick
	// 2. Delta should be negative (more selling)
	// 3. Upper wick shows rejection of higher prices

	isBearish := bodySize < 0
	hasUpperWick := upperWick > absBody*0.3 // Upper wick at least 30% of body
	hasNegativeDelta := candle.Delta < 0

	// Strong confirmation: bearish candle with negative delta
	if isBearish && hasNegativeDelta {
		return true
	}

	// Rejection confirmation: significant upper wick with negative delta
	if hasUpperWick && hasNegativeDelta && upperWick > lowerWick {
		return true
	}

	// Shooting star/inverted hammer: small body, large upper wick
	if bodyRatio < 0.4 && upperWick > lowerWick*2 && hasNegativeDelta {
		return true
	}

	return false
}

// Helper functions
func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// validateDirectionWithVPLevel checks if the signal direction makes sense for the VP level.
func (sa *StreamingAnalyzer) validateDirectionWithVPLevel(vpLevelType string) bool {
	baseLevel := models.GetBaseVPLevel(vpLevelType)
	switch baseLevel {
	case models.VPLevelVAH, models.VPLevelHVNTop:
		// At resistance, expect shorts (rejection) or longs (breakout)
		// Both are valid, let orderflow decide
		return true
	case models.VPLevelVAL, models.VPLevelHVNBot:
		// At support, expect longs (rejection) or shorts (breakdown)
		// Both are valid, let orderflow decide
		return true
	case models.VPLevelPOC:
		// POC can go either way
		return true
	case models.VPLevelLVNTop, models.VPLevelLVNBot:
		// LVN edges - price tends to move through quickly
		return true
	default:
		return true
	}
}

// calculateATR calculates Average True Range from candles.
func (sa *StreamingAnalyzer) calculateATR(candles []models.FootprintCandle) float64 {
	if len(candles) < 2 {
		return 0
	}

	var sum float64
	count := 0

	for i := 1; i < len(candles); i++ {
		tr := candles[i].High - candles[i].Low
		prevClose := candles[i-1].Close

		// True Range = max(high-low, abs(high-prevClose), abs(low-prevClose))
		if h := candles[i].High - prevClose; h > tr {
			tr = h
		}
		if l := prevClose - candles[i].Low; l > tr {
			tr = l
		}

		sum += tr
		count++
	}

	if count == 0 {
		return 0
	}
	return sum / float64(count)
}
