package models

import "time"

// TradeNotification contains all details for a trade notification.
type TradeNotification struct {
	// Trade identification
	Symbol     string    `json:"symbol"`
	Exchange   string    `json:"exchange"`
	Timestamp  time.Time `json:"timestamp"`
	TradeID    string    `json:"trade_id,omitempty"`
	PositionID string    `json:"position_id,omitempty"`

	// Trade direction and type
	Side      string `json:"side"`       // "long" or "short"
	OrderType string `json:"order_type"` // "market" or "limit"

	// Pricing
	EntryPrice   float64 `json:"entry_price"`
	StopLoss     float64 `json:"stop_loss"`
	TakeProfit   float64 `json:"take_profit"`
	CurrentPrice float64 `json:"current_price"`

	// Position sizing
	Quantity   float64 `json:"quantity"`
	AmountUSDT float64 `json:"amount_usdt"`
	Leverage   int     `json:"leverage"`

	// Risk metrics
	SLDistancePct   float64 `json:"sl_distance_pct"`
	TPDistancePct   float64 `json:"tp_distance_pct"`
	RiskRewardRatio float64 `json:"risk_reward_ratio"`
	RiskAmountUSDT  float64 `json:"risk_amount_usdt"`
	PotentialProfit float64 `json:"potential_profit_usdt"`

	// Market context
	MarketStructure    string `json:"market_structure"`    // "bullish", "bearish", "ranged"
	HTFTimeframe       string `json:"htf_timeframe"`       // Higher timeframe for liquidation (e.g., "4h")
	WatchlistTimeframe string `json:"watchlist_timeframe"` // Watchlist/POI timeframe (e.g., "5m")
	LTFTimeframe       string `json:"ltf_timeframe"`       // Entry/execution timeframe (e.g., "1m")

	// Pattern details
	PatternType string  `json:"pattern_type"`        // "CHOCH", "FVG", "OB"
	Algorithm   string  `json:"algorithm,omitempty"` // "structure_break" or "liquidity_sweep"
	POIZoneLow  float64 `json:"poi_zone_low,omitempty"`
	POIZoneHigh float64 `json:"poi_zone_high,omitempty"`

	// Liquidity target
	LiquidityTarget     float64 `json:"liquidity_target,omitempty"`
	LiquidityTargetType string  `json:"liquidity_target_type,omitempty"`

	// Orderflow signals
	Signals        []string `json:"signals,omitempty"`
	OrderflowScore float64  `json:"orderflow_score,omitempty"`

	// Detailed orderflow metrics
	BuyVolume        float64  `json:"buy_volume,omitempty"`        // Total buy volume
	SellVolume       float64  `json:"sell_volume,omitempty"`       // Total sell volume
	Delta            float64  `json:"delta,omitempty"`             // Buy - Sell
	ImbalanceCount   int      `json:"imbalance_count,omitempty"`   // Number of imbalances
	ImbalanceRatio   float64  `json:"imbalance_ratio,omitempty"`   // Avg imbalance ratio
	AbsorptionLevel  float64  `json:"absorption_level,omitempty"`  // Absorption price level
	VPLevelType      string   `json:"vp_level_type,omitempty"`     // POC, VAH, VAL, HVN, LVN
	Confirmation     string   `json:"confirmation,omitempty"`      // Price action confirmation
	AlgorithmDetails []string `json:"algorithm_details,omitempty"` // Detailed algorithm descriptions

	// Chart URLs (for reference, actual screenshots captured separately)
	HTFChartURL       string `json:"htf_chart_url,omitempty"`
	WatchlistChartURL string `json:"watchlist_chart_url,omitempty"`
	LTFChartURL       string `json:"ltf_chart_url,omitempty"`
}

// ChartScreenshot represents a captured chart image.
type ChartScreenshot struct {
	Type     string // "htf", "watchlist", "ltf"
	Symbol   string
	Data     []byte // PNG image data
	Filename string
	Caption  string
}

// NotificationResult contains the result of sending a notification.
type NotificationResult struct {
	Success   bool
	MessageID int
	Error     error
	Timestamp time.Time
}

// PhotoInput represents a photo to be sent via Telegram.
type PhotoInput struct {
	Data     []byte
	Filename string
	Caption  string
}
