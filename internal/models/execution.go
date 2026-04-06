package models

// SLType represents stop loss calculation type.
type SLType string

const (
	SLTypeBehindCandle  SLType = "behind_candle"
	SLTypeLiquidityZone SLType = "liquidity_zone"
)

// OrderType represents order type.
type OrderType string

const (
	OrderTypeMarket OrderType = "market"
	OrderTypeLimit  OrderType = "limit"
)

// TPBracket represents a TP multiplier bracket.
type TPBracket struct {
	MaxSLDistancePct float64 `json:"max_sl_distance_pct"`
	TPMultiplier     float64 `json:"tp_multiplier"`
}

// PatternTPConfig holds per-pattern TP configuration.
type PatternTPConfig struct {
	Enabled           bool        `json:"enabled"`
	DefaultMultiplier float64     `json:"default_multiplier"`
	Brackets          []TPBracket `json:"brackets"`
}

// TradeResult holds the result of trade execution.
type TradeResult struct {
	Symbol    string
	Success   bool
	Direction string
	Error     error
}

// Position represents an active trading position.
type Position struct {
	ID               string
	Pair             string
	Symbol           string
	Side             string  // "long" or "short"
	ActivePos        float64 // Positive for long, negative for short
	AvgPrice         float64
	CurrentSL        float64 // stop_loss_trigger
	CurrentTP        float64 // take_profit_trigger
	Leverage         float64
	MarkPrice        float64
	LiquidationPrice float64
}
