package dto

// TradeHistoryResponse contains both individual trades and aggregated positions.
// @Description Complete trade history with individual trades, positions, and statistics
type TradeHistoryResponse struct {
	Trades    []TradeHistory    `json:"trades"`
	Positions []PositionSummary `json:"positions"`
	Stats     TradeStats        `json:"stats"`
}

// TradeHistory represents a completed trade with PnL.
// @Description Individual completed trade with profit/loss calculation
type TradeHistory struct {
	Pair       string  `json:"pair" example:"B-BTC_USDT"`
	Symbol     string  `json:"symbol" example:"BTCUSDT"`
	Side       string  `json:"side" example:"LONG" enums:"LONG,SHORT"`
	EntryPrice float64 `json:"entry_price" example:"45000.00"`
	ExitPrice  float64 `json:"exit_price" example:"46000.00"`
	Quantity   float64 `json:"quantity" example:"0.1"`
	EntryValue float64 `json:"entry_value" example:"4500.00"`
	ExitValue  float64 `json:"exit_value" example:"4600.00"`
	PnL        float64 `json:"pnl" example:"100.00"`
	PnLPercent float64 `json:"pnl_percent" example:"2.22"`
	Fees       float64 `json:"fees" example:"4.55"`
	NetPnL     float64 `json:"net_pnl" example:"95.45"`
	Result     string  `json:"result" example:"WIN" enums:"WIN,LOSS"`
	ExitReason string  `json:"exit_reason" example:"Take Profit"`
	EntryTime  int64   `json:"entry_time" example:"1710000000"`
	ExitTime   int64   `json:"exit_time" example:"1710003600"`
	Duration   string  `json:"duration" example:"1h 0m"`
	IsPartial  bool    `json:"is_partial,omitempty" example:"false"`
}

// PositionSummary represents an aggregated position (combining partials with final close).
// @Description Aggregated position summary combining partial closes
type PositionSummary struct {
	Pair       string  `json:"pair" example:"B-BTC_USDT"`
	Symbol     string  `json:"symbol" example:"BTCUSDT"`
	Side       string  `json:"side" example:"LONG" enums:"LONG,SHORT"`
	EntryPrice float64 `json:"entry_price" example:"45000.00"`
	EntryTime  int64   `json:"entry_time" example:"1710000000"`
	ExitTime   int64   `json:"exit_time" example:"1710003600"`
	TotalPnL   float64 `json:"total_pnl" example:"150.00"`
	TotalFees  float64 `json:"total_fees" example:"9.10"`
	NetPnL     float64 `json:"net_pnl" example:"140.90"`
	Result     string  `json:"result" example:"WIN" enums:"WIN,LOSS"`
	TradeCount int     `json:"trade_count" example:"2"`
	Duration   string  `json:"duration" example:"1h 0m"`
	ExitReason string  `json:"exit_reason" example:"Take Profit"`
}

// TradeStats contains pre-calculated statistics for the trades.
// @Description Trading statistics and performance metrics
type TradeStats struct {
	TotalTrades    int     `json:"total_trades" example:"50"`
	TotalPositions int     `json:"total_positions" example:"30"`
	PartialCount   int     `json:"partial_count" example:"20"`
	Wins           int     `json:"wins" example:"18"`
	Losses         int     `json:"losses" example:"12"`
	WinRate        float64 `json:"win_rate" example:"60.0"`
	TotalPnL       float64 `json:"total_pnl" example:"1500.00"`
	TotalFees      float64 `json:"total_fees" example:"150.00"`
	NetPnL         float64 `json:"net_pnl" example:"1350.00"`
}
