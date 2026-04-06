package models

import "time"

// CandleCacheData represents OHLCV candle data for cache storage.
type CandleCacheData struct {
	Timestamp string  `json:"timestamp"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
}

// LiquidationCacheData represents liquidation zone data stored in cache.
type LiquidationCacheData struct {
	Symbol            string                     `json:"symbol"`
	Direction         interface{}                `json:"direction"`
	Timestamp         string                     `json:"timestamp"`
	Timeframe         string                     `json:"timeframe"`
	POIZones          interface{}                `json:"liquidation_zones"`
	ServiceVersion    string                     `json:"service_version,omitempty"`
	CurrentPrice      float64                    `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistanceData          `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistanceData          `json:"nearest_resistance,omitempty"`
	Locked            bool                       `json:"locked,omitempty"`
	ManualOverride    bool                       `json:"manual_override,omitempty"`
	LiquidityTargets  *LiquidityTargetsCacheData `json:"liquidity_targets,omitempty"`
}

// LiquidationWithWatchlist extends LiquidationCacheData with watchlist info for API responses.
type LiquidationWithWatchlist struct {
	LiquidationCacheData
	HasWatchlist   bool   `json:"has_watchlist"`
	WatchlistEntry string `json:"watchlist_entry,omitempty"`
}

// LiquidityTargetsCacheData represents HTF swing points as TP targets.
type LiquidityTargetsCacheData struct {
	SellSideLiquidity []LiquidityTargetData `json:"sell_side_liquidity,omitempty"`
	BuySideLiquidity  []LiquidityTargetData `json:"buy_side_liquidity,omitempty"`
}

// LiquidityTargetData represents a single liquidity target.
type LiquidityTargetData struct {
	Price       float64 `json:"price"`
	Index       int     `json:"index"`
	Type        string  `json:"type"`
	Distance    float64 `json:"distance"`
	DistancePct float64 `json:"distance_pct"`
}

// LiquidationZoneCacheData represents a single liquidation zone.
type LiquidationZoneCacheData struct {
	Low             float64          `json:"low"`
	High            float64          `json:"high"`
	RawLow          float64          `json:"raw_low"`
	RawHigh         float64          `json:"raw_high"`
	Type            string           `json:"type"`
	SizePercent     float64          `json:"size_percent"`
	Direction       string           `json:"direction"`
	CandlesAnalyzed int              `json:"candles_analyzed"`
	LastPrice       float64          `json:"last_price"`
	OriginCandle    *CandleCacheData `json:"origin_candle,omitempty"`
	Origin          string           `json:"origin,omitempty"` // "VP_POC", "VP_VAH", "VP_VAL", "VP_HVN"
}

// ZoneDistanceData represents distance calculation from current price to a zone.
type ZoneDistanceData struct {
	Type            string  `json:"type"`
	Distance        float64 `json:"distance"`
	DistancePercent float64 `json:"distance_pct"`
	ZoneLow         float64 `json:"zone_low"`
	ZoneHigh        float64 `json:"zone_high"`
}

// LiquidationCacheDataFull represents full liquidation data with zones parsed.
type LiquidationCacheDataFull struct {
	Symbol            string                     `json:"symbol"`
	Direction         interface{}                `json:"direction"`
	LiquidationZones  []LiquidationZoneCacheData `json:"liquidation_zones"`
	Timestamp         string                     `json:"timestamp"`
	Timeframe         string                     `json:"timeframe"`
	ServiceVersion    string                     `json:"service_version,omitempty"`
	Locked            bool                       `json:"locked,omitempty"`
	ManualOverride    bool                       `json:"manual_override,omitempty"`
	CurrentPrice      float64                    `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistanceData          `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistanceData          `json:"nearest_resistance,omitempty"`
	LiquidityTargets  *LiquidityTargetsCacheData `json:"liquidity_targets,omitempty"`
	AtKeyLevel        bool                       `json:"-"` // Internal flag: price is at key VP level, fetch orderflow
	VPLevelType       string                     `json:"-"` // Internal: which VP level (POC, VAH, VAL, HVN_TOP, etc.)
}

// GetDirection returns the direction as a string.
func (l *LiquidationCacheDataFull) GetDirection() string {
	if l.Direction == nil {
		return DirectionRanged
	}
	if dirStr, ok := l.Direction.(string); ok {
		return dirStr
	}
	if dirMap, ok := l.Direction.(map[string]interface{}); ok {
		if dir, exists := dirMap["direction"]; exists {
			if dirStr, ok := dir.(string); ok {
				return dirStr
			}
		}
	}
	return DirectionRanged
}

// ExecutionCacheData represents trade execution data stored in cache.
type ExecutionCacheData struct {
	Symbol           string           `json:"symbol"`
	Direction        string           `json:"direction"`
	OrderID          string           `json:"order_id,omitempty"`
	OrderType        string           `json:"order_type,omitempty"`
	EntryPrice       float64          `json:"entry_price"`
	SLPrice          float64          `json:"sl_price"`
	TPPrice          float64          `json:"tp_price"`
	Quantity         float64          `json:"quantity"`
	Timestamp        string           `json:"timestamp"`
	PatternCandle    *CandleCacheData `json:"pattern_candle,omitempty"`
	SLDistance       float64          `json:"sl_distance"`
	SLDistancePct    float64          `json:"sl_distance_pct"`
	TPMultiplierUsed float64          `json:"tp_multiplier_used"`
	TPMultiplierSrc  string           `json:"tp_multiplier_source"`
	OrderResult      interface{}      `json:"order_result,omitempty"`
}

// Signal represents a trading signal for persistence.
type Signal struct {
	ID              string    `bson:"_id,omitempty" json:"id"`
	Symbol          string    `bson:"symbol" json:"symbol"`
	Direction       string    `bson:"direction" json:"direction"`
	Pattern         string    `bson:"pattern" json:"pattern"`
	EntryPrice      float64   `bson:"entry_price" json:"entry_price"`
	StopLoss        float64   `bson:"stop_loss" json:"stop_loss"`
	TakeProfit      float64   `bson:"take_profit" json:"take_profit"`
	ZoneType        string    `bson:"zone_type" json:"zone_type"`
	ZoneLow         float64   `bson:"zone_low" json:"zone_low"`
	ZoneHigh        float64   `bson:"zone_high" json:"zone_high"`
	StructureHigh   float64   `bson:"structure_high,omitempty" json:"structure_high,omitempty"`
	StructureLow    float64   `bson:"structure_low,omitempty" json:"structure_low,omitempty"`
	StructureRange  float64   `bson:"structure_range,omitempty" json:"structure_range,omitempty"`
	MarketStructure string    `bson:"market_structure" json:"market_structure"`
	OrderStatus     string    `bson:"order_status" json:"order_status"`
	OrderError      string    `bson:"order_error,omitempty" json:"order_error,omitempty"`
	OrderID         string    `bson:"order_id,omitempty" json:"order_id,omitempty"`
	Timestamp       time.Time `bson:"timestamp" json:"timestamp"`
	CreatedAt       time.Time `bson:"created_at" json:"created_at"`
}

// ============================================
// Watchlist Cache Data (for service_watcher)
// ============================================

// WatchlistCacheData represents a symbol on the watchlist with orderflow signals.
// Published by service_watchlist, consumed by service_watcher.
type WatchlistCacheData struct {
	Symbol           string                     `json:"symbol"`
	Direction        string                     `json:"direction"`        // "long" or "short"
	MarketStructure  string                     `json:"market_structure"` // "bullish", "bearish", "ranged"
	Zone             WatchlistZoneData          `json:"zone"`             // VP-based zone
	Orderflow        *WatchlistOrderflowData    `json:"orderflow,omitempty"`
	LiquidityTargets *LiquidityTargetsCacheData `json:"liquidity_targets,omitempty"` // TP targets
	Timestamp        string                     `json:"timestamp"`
	ExpiresAt        string                     `json:"expires_at"`                   // When this watchlist entry expires
	Timeframe        string                     `json:"timeframe"`                    // Timeframe used for analysis
	SessionStartTime string                     `json:"session_start_time,omitempty"` // Session start time for CVD calculation (RFC3339)
}

// WatchlistZoneData represents the trading zone.
type WatchlistZoneData struct {
	Low     float64 `json:"low"`
	High    float64 `json:"high"`
	Type    string  `json:"type"`     // "support" or "resistance"
	ZoneIdx int     `json:"zone_idx"` // Zone index
}

// WatchlistOrderflowData represents orderflow confirmation data.
type WatchlistOrderflowData struct {
	Signals     []string `json:"signals"`   // Names of triggered algorithms
	Score       float64  `json:"score"`     // Combined score
	Direction   string   `json:"direction"` // "long" or "short"
	EntryPrice  float64  `json:"entry_price"`
	StopLoss    float64  `json:"stop_loss"`
	PatternName string   `json:"pattern_name"` // Display name

	// Detailed orderflow metrics
	Timestamp       string  `json:"timestamp"`        // When signal was detected
	BuyVolume       float64 `json:"buy_volume"`       // Total buy volume in candle
	SellVolume      float64 `json:"sell_volume"`      // Total sell volume in candle
	Delta           float64 `json:"delta"`            // Buy - Sell volume
	ImbalanceCount  int     `json:"imbalance_count"`  // Number of imbalances detected
	ImbalanceRatio  float64 `json:"imbalance_ratio"`  // Avg imbalance ratio
	AbsorptionLevel float64 `json:"absorption_level"` // Price level of absorption
	VPLevelType     string  `json:"vp_level_type"`    // POC, VAH, VAL, HVN, LVN
	Confirmation    string  `json:"confirmation"`     // Price action confirmation type

	// Algorithm-specific details (descriptions from each triggered algorithm)
	AlgorithmDetails []string `json:"algorithm_details,omitempty"` // Detailed descriptions
}

// =============================================================================
// VOLUME PROFILE CACHE DATA
// =============================================================================

// VolumeProfileCacheData represents Volume Profile analysis stored in cache.
// This replaces DirectionCacheData and LiquidationCacheData.
type VolumeProfileCacheData struct {
	Symbol    string `json:"symbol"`
	Timeframe string `json:"timeframe"`
	Timestamp string `json:"timestamp"`

	// Key levels
	POC float64 `json:"poc"` // Point of Control - price with highest volume
	VAH float64 `json:"vah"` // Value Area High - upper boundary of 70% volume
	VAL float64 `json:"val"` // Value Area Low - lower boundary of 70% volume

	// Volume nodes
	HVNs []VolumeNodeCacheData `json:"hvns"` // High Volume Nodes
	LVNs []VolumeNodeCacheData `json:"lvns"` // Low Volume Nodes

	// Price level distribution for histogram rendering
	PriceLevels []PriceLevelCacheData `json:"price_levels"`

	// Trading zones derived from VP
	TradingZones []VPTradingZoneCacheData `json:"trading_zones"`

	// Statistics
	TotalVolume  float64 `json:"total_volume"`
	ValueAreaPct float64 `json:"value_area_pct"` // Actual % of volume in VA
	PriceRange   float64 `json:"price_range"`
	TickSize     float64 `json:"tick_size"`
	LevelCount   int     `json:"level_count"`
	CandlesUsed  int     `json:"candles_used"`

	// Session info
	SessionStart string `json:"session_start"`
	SessionEnd   string `json:"session_end"`
	SessionType  string `json:"session_type"` // "daily", "weekly", "custom", "session"
	SessionName  string `json:"session_name"` // Session name for session-based VP (e.g., "Asia", "London", "NY")

	// Current price context
	CurrentPrice      float64 `json:"current_price"`
	PriceRelativeToVA string  `json:"price_relative_to_va"` // "above_va", "inside_va", "below_va"
}

// PriceLevelCacheData represents volume at a specific price level for histogram.
type PriceLevelCacheData struct {
	Price     float64 `json:"price"`
	Volume    float64 `json:"volume"`
	VolumePct float64 `json:"volume_pct"` // Percentage of total volume (0-100)
	IsPOC     bool    `json:"is_poc"`     // Is this the Point of Control?
	InVA      bool    `json:"in_va"`      // Is this inside the Value Area?
}

// VolumeNodeCacheData represents a volume node (HVN or LVN) for cache.
type VolumeNodeCacheData struct {
	Price      float64 `json:"price"`       // Center price
	Low        float64 `json:"low"`         // Lower boundary
	High       float64 `json:"high"`        // Upper boundary
	Volume     float64 `json:"volume"`      // Total volume
	VolumePct  float64 `json:"volume_pct"`  // Percentage of total volume
	Strength   float64 `json:"strength"`    // 0-1, higher = stronger
	LevelCount int     `json:"level_count"` // Number of price levels
}

// VPTradingZoneCacheData represents a VP-based trading zone for cache.
type VPTradingZoneCacheData struct {
	Type     string  `json:"type"` // "poc", "vah", "val", "hvn_support", "hvn_resistance", "lvn"
	Low      float64 `json:"low"`
	High     float64 `json:"high"`
	Price    float64 `json:"price"`    // Center price
	Strength float64 `json:"strength"` // 0-1
	Volume   float64 `json:"volume"`
	IsTarget bool    `json:"is_target"` // True for LVNs (target zones, not entry)
}

// VolumeProfileWithWatchlist extends VolumeProfileCacheData with watchlist info.
type VolumeProfileWithWatchlist struct {
	VolumeProfileCacheData
	HasWatchlist      bool   `json:"has_watchlist"`
	WatchlistEntry    string `json:"watchlist_entry,omitempty"`
	StructureVPCount  int    `json:"structure_vp_count"` // Number of structure-based VPs
	BullishStructures int    `json:"bullish_structures"` // Bullish OB zones
	BearishStructures int    `json:"bearish_structures"` // Bearish OB zones
}

// GetPriceContext returns the price position relative to Value Area.
func (vp *VolumeProfileCacheData) GetPriceContext() string {
	if vp.CurrentPrice > vp.VAH {
		return PriceContextAboveVA
	} else if vp.CurrentPrice < vp.VAL {
		return PriceContextBelowVA
	}
	return PriceContextInsideVA
}

// GetNearestZone returns the nearest trading zone to current price.
func (vp *VolumeProfileCacheData) GetNearestZone() *VPTradingZoneCacheData {
	if len(vp.TradingZones) == 0 {
		return nil
	}

	var nearest *VPTradingZoneCacheData
	minDistance := float64(999999999)

	for i := range vp.TradingZones {
		zone := &vp.TradingZones[i]
		distance := vp.CurrentPrice - zone.Price
		if distance < 0 {
			distance = -distance
		}
		if distance < minDistance {
			minDistance = distance
			nearest = zone
		}
	}

	return nearest
}

// GetZonesAbovePrice returns trading zones above the given price.
func (vp *VolumeProfileCacheData) GetZonesAbovePrice(price float64) []VPTradingZoneCacheData {
	var zones []VPTradingZoneCacheData
	for _, zone := range vp.TradingZones {
		if zone.Price > price {
			zones = append(zones, zone)
		}
	}
	return zones
}

// GetZonesBelowPrice returns trading zones below the given price.
func (vp *VolumeProfileCacheData) GetZonesBelowPrice(price float64) []VPTradingZoneCacheData {
	var zones []VPTradingZoneCacheData
	for _, zone := range vp.TradingZones {
		if zone.Price < price {
			zones = append(zones, zone)
		}
	}
	return zones
}

// =============================================================================
// STRUCTURE-BASED VOLUME PROFILE (Consolidation → Impulsive Move)
// =============================================================================

// StructureVPCacheData represents a Volume Profile anchored to a market structure pattern.
// This is calculated from consolidation zones followed by impulsive moves (Order Blocks).
type StructureVPCacheData struct {
	Symbol    string `json:"symbol"`
	Timestamp string `json:"timestamp"`

	// Structure identification
	StructureID   string `json:"structure_id"`   // Unique ID for this structure
	StructureType string `json:"structure_type"` // "orderblock", "consolidation", "swing", "session"
	Direction     string `json:"direction"`      // "bullish" or "bearish"
	SessionName   string `json:"session_name"`   // Session name for session-based VP (e.g., "Asia", "London", "NY")

	// Time range of the structure
	StartTime string `json:"start_time"` // When the consolidation started
	EndTime   string `json:"end_time"`   // When the impulsive move ended

	// Candle indices (relative to the fetched data)
	ConsolidationStartIdx int `json:"consolidation_start_idx"`
	ConsolidationEndIdx   int `json:"consolidation_end_idx"`
	ImpulsiveStartIdx     int `json:"impulsive_start_idx"`
	ImpulsiveEndIdx       int `json:"impulsive_end_idx"`

	// Key levels from the consolidation zone
	POC float64 `json:"poc"` // Point of Control within consolidation
	VAH float64 `json:"vah"` // Value Area High
	VAL float64 `json:"val"` // Value Area Low

	// Zone boundaries (from the Order Block candle)
	ZoneHigh float64 `json:"zone_high"`
	ZoneLow  float64 `json:"zone_low"`

	// Volume distribution within the consolidation
	PriceLevels []PriceLevelCacheData `json:"price_levels"`

	// Statistics
	TotalVolume     float64 `json:"total_volume"`
	ValueAreaPct    float64 `json:"value_area_pct"`
	CandlesInRange  int     `json:"candles_in_range"`
	ImpulsiveCount  int     `json:"impulsive_count"`  // Number of impulsive candles
	DisplacementPct float64 `json:"displacement_pct"` // How far price moved from consolidation

	// Strength metrics
	Strength float64 `json:"strength"` // Overall pattern strength (0-1)

	// Current price context
	CurrentPrice   float64 `json:"current_price"`
	DistanceToZone float64 `json:"distance_to_zone"` // % distance from current price to zone
	IsInZone       bool    `json:"is_in_zone"`       // Is price currently in the zone?
	IsMitigated    bool    `json:"is_mitigated"`     // Has price returned to the zone?
}

// StructureVPCollection holds all structure-based VPs for a symbol.
type StructureVPCollection struct {
	Symbol     string                 `json:"symbol"`
	Timestamp  string                 `json:"timestamp"`
	Timeframe  string                 `json:"timeframe"`  // Analysis timeframe (e.g., "5m")
	LookbackH  int                    `json:"lookback_h"` // Hours of lookback (e.g., 72)
	Structures []StructureVPCacheData `json:"structures"`

	// Summary stats
	BullishCount int `json:"bullish_count"`
	BearishCount int `json:"bearish_count"`
	ActiveCount  int `json:"active_count"` // Not yet mitigated
}
