package models

// WatchlistPotentialTrade represents a trade candidate found during watchlist analysis.
// Watchlist publishes patterns with entry zones; execution service handles SL/TP/R:R.
type WatchlistPotentialTrade struct {
	Symbol           string
	Pattern          *PatternResult
	Zone             LiquidationZoneCacheData
	ZoneIdx          int
	MarketStructure  string
	MarketPrice      float64
	LiquidityTargets *LiquidityTargetsCacheData
	VPLevelType      string // Which VP level triggered: POC, VAH, VAL, HVN_TOP, HVN_BOT, LVN_TOP, LVN_BOT
}

// WatchlistAnalysisResult holds results from analyzing a single symbol.
type WatchlistAnalysisResult struct {
	Symbol      string
	LimitOrders []*WatchlistPotentialTrade
}

// WatchlistAnalysisJob represents a job for the worker pool with pre-fetched data.
type WatchlistAnalysisJob struct {
	Symbol      string
	ZoneData    *LiquidationCacheDataFull
	MarketPrice float64
	VPLevelType string // Which VP level the price is at
}

// PublishedSymbolInfo represents a symbol entry published to the watchlist for logging.
type PublishedSymbolInfo struct {
	Symbol      string
	OrderType   string // long or short
	ZoneLow     float64
	ZoneHigh    float64
	ZoneType    string // Orderflow signal type
	VPLevelType string // Which VP level: POC, VAH, VAL, HVN_TOP, HVN_BOT, LVN_TOP, LVN_BOT
}
