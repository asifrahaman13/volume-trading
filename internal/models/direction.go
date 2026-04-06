package models

// MarketStructureConfig holds configuration for market structure analysis.
type MarketStructureConfig struct {
	SwingLookback int  // Lookback for swing point detection (default: 5)
	MinSwings     int  // Minimum swings required to establish direction (default: 2)
	MaxAgeCandles int  // Maximum age of structure events to consider (0 = no limit)
	DebugEnabled  bool // Enable debug logging
}
