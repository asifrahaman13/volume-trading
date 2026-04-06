package models

import (
	"time"
)

// CandleData represents OHLCV candle data for storage/serialization.
type CandleData struct {
	Timestamp string  `json:"timestamp"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
}

// LiquidationZone represents a POI zone with full metadata.
// Used by the watchlist service for zone-based analysis.
type LiquidationZone struct {
	Low             float64
	High            float64
	RawLow          float64
	RawHigh         float64
	ZoneType        string // "normal_support", "breakout_support", etc.
	Direction       string
	CandlesAnalyzed int
	LastPrice       float64
	SizePercent     float64
	OriginCandle    *CandleData
	Origin          string    `json:"origin"`            // "OB", "FVG", "OTE", "EQH", "EQL", "SWING", "VAH", "VAL", "POC", "HVN"
	OriginCandleIdx int       `json:"origin_candle_idx"` // Candle index in HTF timeframe for dynamic CHOCH calculation
	CreatedAt       time.Time `json:"created_at"`
}

// StructureBreak represents a significant market structure break.
// Used by CHOCH detection algorithms.
type StructureBreak struct {
	SwingPrice   float64 // The structure level that was broken
	SwingIndex   int     // Index of the swing point
	BreakIndex   int     // Index where the break occurred
	ExtremePoint float64 // The most extreme point reached after the break
}
