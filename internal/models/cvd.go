// Package models contains data structures used across the application.
package models

import "time"

// CVDPoint represents a single CVD data point.
type CVDPoint struct {
	Time      time.Time `json:"time"`
	Timestamp int64     `json:"timestamp"`
	Delta     float64   `json:"delta"`    // Per-candle delta (buy - sell)
	CVD       float64   `json:"cvd"`      // Cumulative delta
	BuyVol    float64   `json:"buy_vol"`  // Buy volume for this candle
	SellVol   float64   `json:"sell_vol"` // Sell volume for this candle
}

// CVDResult contains the full CVD calculation result.
type CVDResult struct {
	Symbol    string     `json:"symbol"`
	Timeframe string     `json:"timeframe"`
	StartTime time.Time  `json:"start_time"`
	EndTime   time.Time  `json:"end_time"`
	Points    []CVDPoint `json:"points"`

	// Summary stats
	TotalDelta    float64 `json:"total_delta"`    // Final CVD value
	MaxCVD        float64 `json:"max_cvd"`        // Highest CVD reached
	MinCVD        float64 `json:"min_cvd"`        // Lowest CVD reached
	TotalBuyVol   float64 `json:"total_buy_vol"`  // Total buy volume
	TotalSellVol  float64 `json:"total_sell_vol"` // Total sell volume
	BuyDominance  float64 `json:"buy_dominance"`  // Buy volume / total volume
	SellDominance float64 `json:"sell_dominance"` // Sell volume / total volume
}

// CVDConfirmation holds the result of CVD slope confirmation check.
type CVDConfirmation struct {
	IsValid      bool    `json:"is_valid"`
	Slope        float64 `json:"slope"`
	Direction    string  `json:"direction"` // Use CVDDirection* constants
	LookbackUsed int     `json:"lookback_used"`
	StartCVD     float64 `json:"start_cvd"`
	EndCVD       float64 `json:"end_cvd"`
}
