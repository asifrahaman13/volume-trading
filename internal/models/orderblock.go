// Package models contains data structures used across the application.
package models

// OrderBlockConfig holds configuration for Order Block detection.
type OrderBlockConfig struct {
	MinImpulsive      int     // Minimum impulsive candles in the move (default: 2)
	MaxLookback       int     // Maximum candles to look back for OB (default: 200)
	DisplacementMult  float64 // Displacement must be >= this × OB body (default: 2.0)
	MaxOppositeInMove int     // Max opposite candles allowed within impulsive move (default: 2)
	ATRPeriod         int     // ATR period for zone selection (default: 14)
	ATRMultiplier     float64 // If candle range > ATR × this, use body (default: 0.786)
	SwingLookback     int     // Swing lookback for BOS validation (default: 5)
}

// OrderBlockResult represents a detected Order Block pattern.
type OrderBlockResult struct {
	CandleIdx         int    // Index of the OB candle in the slice
	Candle            Candle // The OB candle itself
	High              float64
	Low               float64
	Direction         string  // Use Direction* constants (DirectionBullish, DirectionBearish)
	Strength          float64 // Displacement ratio (higher = stronger)
	ImpulsiveCount    int     // Number of impulsive candles in the move
	OppositeCount     int     // Number of opposite candles within the move
	Age               int     // Candles since OB formed
	ImpulsiveStartIdx int     // Start of impulsive move (OB candle)
	ImpulsiveEndIdx   int     // End of impulsive move
}

// ImpulsiveMove tracks the impulsive move details.
type ImpulsiveMove struct {
	OBCandleIdx   int // Index of the Order Block candle
	EndIdx        int // End of the impulsive move
	Count         int // Number of impulsive candles
	OppositeCount int // Number of opposite candles within the move
}
