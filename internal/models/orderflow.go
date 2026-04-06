// Package models contains data structures used across the application.
package models

import (
	"math"
	"time"
)

// FootprintCandle represents a candle with orderflow data at each price level.
type FootprintCandle struct {
	Timestamp  time.Time
	Open       float64
	High       float64
	Low        float64
	Close      float64
	BuyVolume  float64
	SellVolume float64
	Delta      float64 // BuyVolume - SellVolume
	Levels     []PriceLevel
}

// PriceLevel represents volume data at a specific price level within a candle.
type PriceLevel struct {
	Price     float64
	BuyVol    float64
	SellVol   float64
	BuyCount  int
	SellCount int
	Delta     float64 // BuyVol - SellVol
}

// OrderflowSignal represents an orderflow signal.
type OrderflowSignal struct {
	Direction   OrderflowDirection
	Algorithm   OrderflowAlgorithm
	Description string
	Timestamp   time.Time
}

// OrderflowDirection represents trade direction from orderflow analysis.
type OrderflowDirection int

const (
	OrderflowDirectionNone OrderflowDirection = iota
	OrderflowDirectionLong
	OrderflowDirectionShort
)

func (d OrderflowDirection) String() string {
	switch d {
	case OrderflowDirectionLong:
		return "LONG"
	case OrderflowDirectionShort:
		return "SHORT"
	default:
		return "NONE"
	}
}

// OrderflowAlgorithm identifies which algorithm generated a signal.
type OrderflowAlgorithm string

const (
	AlgoDeltaExhaustion         OrderflowAlgorithm = "delta_exhaustion"
	AlgoAbsorption              OrderflowAlgorithm = "absorption"
	AlgoImbalanceFlip           OrderflowAlgorithm = "imbalance_flip"
	AlgoVolumeSpikeNoProgress   OrderflowAlgorithm = "volume_spike_no_progress"
	AlgoStackedImbalanceFailure OrderflowAlgorithm = "stacked_imbalance_failure"
	AlgoZoneImbalance           OrderflowAlgorithm = "zone_imbalance"
)

// CombinedOrderflowSignal represents the combined result from all algorithms.
type CombinedOrderflowSignal struct {
	Direction    OrderflowDirection
	TotalScore   float64
	Signals      []OrderflowSignal
	IsValid      bool
	Confirmation string
}

// DiagonalImbalance represents a diagonal imbalance between two price levels.
// Professional footprint analysis compares diagonal levels:
// - Buy imbalance: BuyVol at price N vs SellVol at price N+1 (tick above)
// - Sell imbalance: SellVol at price N vs BuyVol at price N-1 (tick below)
type DiagonalImbalance struct {
	Price     float64
	IsBuy     bool // true = buy imbalance (bullish), false = sell imbalance (bearish)
	Ratio     float64
	Volume    float64 // The dominant volume
	OppVolume float64 // The opposing volume
}

// FootprintCandle helper methods

// IsBullish returns true if the candle closed higher than it opened.
func (c *FootprintCandle) IsBullish() bool {
	return c.Close > c.Open
}

// IsBearish returns true if the candle closed lower than it opened.
func (c *FootprintCandle) IsBearish() bool {
	return c.Close < c.Open
}

// Range returns the candle's price range.
func (c *FootprintCandle) Range() float64 {
	return c.High - c.Low
}

// BodySize returns the absolute body size.
func (c *FootprintCandle) BodySize() float64 {
	return math.Abs(c.Close - c.Open)
}

// BodyRatio returns body size / range ratio.
func (c *FootprintCandle) BodyRatio() float64 {
	r := c.Range()
	if r == 0 {
		return 0
	}
	return c.BodySize() / r
}

// TotalVolume returns buy + sell volume.
func (c *FootprintCandle) TotalVolume() float64 {
	return c.BuyVolume + c.SellVolume
}

// DeltaPercent returns delta as percentage of total volume.
func (c *FootprintCandle) DeltaPercent() float64 {
	total := c.TotalVolume()
	if total == 0 {
		return 0
	}
	return (c.Delta / total) * 100
}

// GetLevelAtPrice returns the price level closest to the given price.
func (c *FootprintCandle) GetLevelAtPrice(price float64) *PriceLevel {
	var closest *PriceLevel
	minDiff := math.MaxFloat64
	for i := range c.Levels {
		diff := math.Abs(c.Levels[i].Price - price)
		if diff < minDiff {
			minDiff = diff
			closest = &c.Levels[i]
		}
	}
	return closest
}

// GetLevelsInRange returns all price levels within the given price range.
func (c *FootprintCandle) GetLevelsInRange(low, high float64) []PriceLevel {
	var levels []PriceLevel
	for _, level := range c.Levels {
		if level.Price >= low && level.Price <= high {
			levels = append(levels, level)
		}
	}
	return levels
}

// GetDiagonalImbalances finds diagonal imbalances in the candle.
// This is the professional footprint method:
// - Buy Imbalance: BuyVol[N] vs SellVol[N+1] - buyers at N overwhelming sellers at N+1
// - Sell Imbalance: SellVol[N] vs BuyVol[N-1] - sellers at N overwhelming buyers at N-1
func (c *FootprintCandle) GetDiagonalImbalances(ratio float64, minVolume float64) []DiagonalImbalance {
	if len(c.Levels) < 2 {
		return nil
	}

	// Sort levels by price ascending
	sortedLevels := make([]PriceLevel, len(c.Levels))
	copy(sortedLevels, c.Levels)

	// Simple bubble sort for small arrays
	for i := 0; i < len(sortedLevels)-1; i++ {
		for j := 0; j < len(sortedLevels)-i-1; j++ {
			if sortedLevels[j].Price > sortedLevels[j+1].Price {
				sortedLevels[j], sortedLevels[j+1] = sortedLevels[j+1], sortedLevels[j]
			}
		}
	}

	var imbalances []DiagonalImbalance

	for i := 0; i < len(sortedLevels)-1; i++ {
		lower := sortedLevels[i]
		upper := sortedLevels[i+1]

		// Buy Imbalance: BuyVol at lower price vs SellVol at upper price
		// Aggressive buyers at lower level overwhelming passive sellers at upper level
		if upper.SellVol > 0 && lower.BuyVol >= minVolume {
			buyRatio := lower.BuyVol / upper.SellVol
			if buyRatio >= ratio {
				imbalances = append(imbalances, DiagonalImbalance{
					Price:     lower.Price,
					IsBuy:     true,
					Ratio:     buyRatio,
					Volume:    lower.BuyVol,
					OppVolume: upper.SellVol,
				})
			}
		} else if upper.SellVol == 0 && lower.BuyVol >= minVolume {
			// No sellers above = strong buy imbalance
			imbalances = append(imbalances, DiagonalImbalance{
				Price:     lower.Price,
				IsBuy:     true,
				Ratio:     ratio * 2, // Strong signal
				Volume:    lower.BuyVol,
				OppVolume: 0,
			})
		}

		// Sell Imbalance: SellVol at upper price vs BuyVol at lower price
		// Aggressive sellers at upper level overwhelming passive buyers at lower level
		if lower.BuyVol > 0 && upper.SellVol >= minVolume {
			sellRatio := upper.SellVol / lower.BuyVol
			if sellRatio >= ratio {
				imbalances = append(imbalances, DiagonalImbalance{
					Price:     upper.Price,
					IsBuy:     false,
					Ratio:     sellRatio,
					Volume:    upper.SellVol,
					OppVolume: lower.BuyVol,
				})
			}
		} else if lower.BuyVol == 0 && upper.SellVol >= minVolume {
			// No buyers below = strong sell imbalance
			imbalances = append(imbalances, DiagonalImbalance{
				Price:     upper.Price,
				IsBuy:     false,
				Ratio:     ratio * 2, // Strong signal
				Volume:    upper.SellVol,
				OppVolume: 0,
			})
		}
	}

	return imbalances
}

// CountDiagonalImbalances counts buy and sell diagonal imbalances in the candle.
func (c *FootprintCandle) CountDiagonalImbalances(ratio float64, minVolume float64) (buyCount, sellCount int) {
	imbalances := c.GetDiagonalImbalances(ratio, minVolume)
	for _, imb := range imbalances {
		if imb.IsBuy {
			buyCount++
		} else {
			sellCount++
		}
	}
	return
}

// HasDiagonalImbalancesInRange checks if there are diagonal imbalances within a price range.
// Used to check if imbalances are at the liquidation zone.
func (c *FootprintCandle) HasDiagonalImbalancesInRange(ratio float64, minVolume float64, lowPrice, highPrice float64) (buyCount, sellCount int) {
	imbalances := c.GetDiagonalImbalances(ratio, minVolume)
	for _, imb := range imbalances {
		if imb.Price >= lowPrice && imb.Price <= highPrice {
			if imb.IsBuy {
				buyCount++
			} else {
				sellCount++
			}
		}
	}
	return
}

// PriceLevel helper methods

// IsImbalance returns true if the level has a significant imbalance (simple horizontal check).
// For professional diagonal imbalance, use FootprintCandle.GetDiagonalImbalances instead.
func (l *PriceLevel) IsImbalance(ratio float64) (isBuyImbalance, isSellImbalance bool) {
	if l.SellVol > 0 && l.BuyVol/l.SellVol >= ratio {
		return true, false
	}
	if l.BuyVol > 0 && l.SellVol/l.BuyVol >= ratio {
		return false, true
	}
	// Handle zero cases
	if l.SellVol == 0 && l.BuyVol > 0 {
		return true, false
	}
	if l.BuyVol == 0 && l.SellVol > 0 {
		return false, true
	}
	return false, false
}

// TotalVolume returns total volume at this level.
func (l *PriceLevel) TotalVolume() float64 {
	return l.BuyVol + l.SellVol
}
