package models

// PatternType represents the type of trading pattern.
type PatternType string

const (
	PatternOrderflow PatternType = "orderflow" // Orderflow-based entry (scalping)
)

// TradeDirection represents trade direction.
type TradeDirection string

const (
	DirectionLong  TradeDirection = TradeSideLong
	DirectionShort TradeDirection = TradeSideShort
)

// PatternResult holds the result of pattern detection.
type PatternResult struct {
	Direction      TradeDirection
	PatternType    PatternType
	PatternSLPrice float64
	PatternCandle  *Candle
	EntryPrice     float64
	StructureHigh  float64 // High of the detected structure
	StructureLow   float64 // Low of the detected structure

	// Orderflow specific fields
	OrderflowSignals []string // Names of triggered orderflow algorithms
	OrderflowScore   float64  // Combined orderflow score
}

// ConfirmationResult holds the result of trade confirmation.
type ConfirmationResult struct {
	Type      string  // Type of confirmation (e.g., "orderflow", "ltf_choch")
	CandleIdx int     // Index of the confirmation candle
	Candle    *Candle // The confirmation candle
	StopLoss  float64 // Suggested stop loss price
}

// PatternConfig holds configuration for pattern detection.
type PatternConfig struct {
	// Risk Management Settings
	SLBufferPercent float64 // Stop Loss buffer percentage (e.g., 0.002 = 0.2%)
}
