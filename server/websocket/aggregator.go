// Package websocket provides WebSocket handlers for real-time data streaming.
package websocket

import (
	"math"
	"sort"
	"sync"
	"time"
)

// FootprintAggregator aggregates trades into footprint candles with bubbles.
type FootprintAggregator struct {
	symbol         string
	candleDuration time.Duration

	// Current candle data
	currentCandle *FootprintCandle
	levels        map[float64]*priceLevel // Price -> volume data
	mu            sync.RWMutex

	// Candle timing
	candleStart time.Time
	candleEnd   time.Time

	// Price precision (tick size)
	tickSize float64
}

// priceLevel holds buy/sell volume at a specific price.
type priceLevel struct {
	Price   float64
	BuyVol  float64
	SellVol float64
}

// NewFootprintAggregator creates a new footprint aggregator.
func NewFootprintAggregator(symbol string, candleDuration time.Duration) *FootprintAggregator {
	now := time.Now()
	candleStart := now.Truncate(candleDuration)
	candleEnd := candleStart.Add(candleDuration)

	return &FootprintAggregator{
		symbol:         symbol,
		candleDuration: candleDuration,
		levels:         make(map[float64]*priceLevel),
		candleStart:    candleStart,
		candleEnd:      candleEnd,
		tickSize:       0.01, // Default tick size, will be adjusted based on price
	}
}

// AddTrade adds a trade to the current candle.
func (a *FootprintAggregator) AddTrade(price, quantity float64, isBuyer bool, timestamp time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Check if we need to start a new candle
	if timestamp.After(a.candleEnd) || timestamp.Equal(a.candleEnd) {
		a.finalizeCandle()
		a.startNewCandle(timestamp)
	}

	// Round price to tick size
	roundedPrice := a.roundToTick(price)

	// Get or create price level
	level, exists := a.levels[roundedPrice]
	if !exists {
		level = &priceLevel{Price: roundedPrice}
		a.levels[roundedPrice] = level
	}

	// Add volume
	if isBuyer {
		level.BuyVol += quantity
	} else {
		level.SellVol += quantity
	}

	// Update OHLC
	if a.currentCandle == nil {
		a.currentCandle = &FootprintCandle{
			Symbol:    a.symbol,
			Timestamp: a.candleStart.UnixMilli(),
			Open:      price,
			High:      price,
			Low:       price,
			Close:     price,
		}
	}

	if price > a.currentCandle.High {
		a.currentCandle.High = price
	}
	if price < a.currentCandle.Low {
		a.currentCandle.Low = price
	}
	a.currentCandle.Close = price
	a.currentCandle.Volume += quantity

	if isBuyer {
		a.currentCandle.Delta += quantity
	} else {
		a.currentCandle.Delta -= quantity
	}
}

// GetCurrentCandle returns the current candle with bubbles.
func (a *FootprintAggregator) GetCurrentCandle() *FootprintCandle {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if a.currentCandle == nil {
		return nil
	}

	// Create a copy with bubbles
	candle := *a.currentCandle
	candle.Bubbles = a.buildBubbles()

	return &candle
}

// buildBubbles creates bubble data from price levels.
func (a *FootprintAggregator) buildBubbles() []FootprintBubble {
	if len(a.levels) == 0 {
		return nil
	}

	// Sort levels by price
	prices := make([]float64, 0, len(a.levels))
	for price := range a.levels {
		prices = append(prices, price)
	}
	sort.Float64s(prices)

	bubbles := make([]FootprintBubble, 0, len(prices))
	for _, price := range prices {
		level := a.levels[price]
		totalVol := level.BuyVol + level.SellVol
		if totalVol == 0 {
			continue
		}

		delta := level.BuyVol - level.SellVol
		isBuyer := delta > 0

		// Calculate imbalance ratio
		var imbalance float64
		if isBuyer && level.SellVol > 0 {
			imbalance = level.BuyVol / level.SellVol
		} else if !isBuyer && level.BuyVol > 0 {
			imbalance = level.SellVol / level.BuyVol
		} else {
			imbalance = 10.0 // Max imbalance when one side is 0
		}
		if imbalance > 10 {
			imbalance = 10
		}

		bubbles = append(bubbles, FootprintBubble{
			Price:     price,
			BuyVol:    level.BuyVol,
			SellVol:   level.SellVol,
			Delta:     delta,
			TotalVol:  totalVol,
			Imbalance: imbalance,
			IsBuyer:   isBuyer,
		})
	}

	return bubbles
}

// finalizeCandle finalizes the current candle.
func (a *FootprintAggregator) finalizeCandle() {
	// Current candle is complete, could be stored/sent here
	// For now, we just reset
}

// startNewCandle starts a new candle.
func (a *FootprintAggregator) startNewCandle(timestamp time.Time) {
	a.candleStart = timestamp.Truncate(a.candleDuration)
	a.candleEnd = a.candleStart.Add(a.candleDuration)
	a.currentCandle = nil
	a.levels = make(map[float64]*priceLevel)
}

// roundToTick rounds a price to the nearest tick size.
func (a *FootprintAggregator) roundToTick(price float64) float64 {
	// Dynamically adjust tick size based on price
	tickSize := a.getTickSize(price)
	return math.Round(price/tickSize) * tickSize
}

// getTickSize returns appropriate tick size based on price.
func (a *FootprintAggregator) getTickSize(price float64) float64 {
	// Use appropriate tick size based on price magnitude
	switch {
	case price >= 10000:
		return 1.0 // $1 ticks for BTC-like prices
	case price >= 1000:
		return 0.1
	case price >= 100:
		return 0.01
	case price >= 10:
		return 0.001
	case price >= 1:
		return 0.0001
	case price >= 0.1:
		return 0.00001
	default:
		return 0.000001
	}
}

// SetTickSize sets a custom tick size.
func (a *FootprintAggregator) SetTickSize(tickSize float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tickSize = tickSize
}
