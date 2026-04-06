// Package models contains data structures used across the application.
package models

import "time"

// VolumeProfile represents a complete volume profile analysis.
type VolumeProfile struct {
	Symbol    string    `json:"symbol"`
	Timeframe string    `json:"timeframe"`
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`

	// Key levels
	POC float64 `json:"poc"` // Point of Control - price with highest volume
	VAH float64 `json:"vah"` // Value Area High - upper boundary of 70% volume
	VAL float64 `json:"val"` // Value Area Low - lower boundary of 70% volume

	// Volume nodes
	HVNs []VolumeNode `json:"hvns"` // High Volume Nodes - clusters of high volume
	LVNs []VolumeNode `json:"lvns"` // Low Volume Nodes - gaps/thin volume areas

	// Raw distribution
	PriceLevels []VPPriceLevel `json:"price_levels"`

	// Statistics
	TotalVolume  float64 `json:"total_volume"`
	ValueAreaPct float64 `json:"value_area_pct"` // Actual % of volume in VA (should be ~70%)
	PriceRange   float64 `json:"price_range"`    // High - Low
	TickSize     float64 `json:"tick_size"`      // Price increment per level
	LevelCount   int     `json:"level_count"`    // Number of price levels
	CandlesUsed  int     `json:"candles_used"`   // Number of candles analyzed
}

// VolumeNode represents a significant volume area (HVN or LVN).
type VolumeNode struct {
	Price      float64 `json:"price"`       // Center price of the node
	Low        float64 `json:"low"`         // Lower boundary
	High       float64 `json:"high"`        // Upper boundary
	Volume     float64 `json:"volume"`      // Total volume in this node
	VolumePct  float64 `json:"volume_pct"`  // Percentage of total volume
	Strength   float64 `json:"strength"`    // Relative strength (0-1)
	LevelCount int     `json:"level_count"` // Number of price levels in this node
}

// VPPriceLevel represents volume at a specific price level in Volume Profile.
type VPPriceLevel struct {
	Price     float64 `json:"price"`
	Volume    float64 `json:"volume"`
	VolumePct float64 `json:"volume_pct"` // Percentage of total volume
	BuyVol    float64 `json:"buy_vol"`    // Buy volume (if available)
	SellVol   float64 `json:"sell_vol"`   // Sell volume (if available)
	Delta     float64 `json:"delta"`      // Buy - Sell
}

// VolumeProfileConfig holds configuration for Volume Profile calculation.
type VolumeProfileConfig struct {
	ValueAreaPct    float64 `yaml:"value_area_pct"`     // Value Area percentage (default 70%)
	NumLevels       int     `yaml:"num_levels"`         // Number of price levels
	HVNMinVolumePct float64 `yaml:"hvn_min_volume_pct"` // Minimum volume % for HVN
	LVNMaxVolumePct float64 `yaml:"lvn_max_volume_pct"` // Maximum volume % for LVN
	MinNodeLevels   int     `yaml:"min_node_levels"`    // Minimum consecutive levels for a node
	SessionType     string  `yaml:"session_type"`       // Use SessionType* constants
	SessionHours    int     `yaml:"session_hours"`      // Custom session duration
}

// TradingZone represents a VP-based trading zone.
type TradingZone struct {
	Type     string  `json:"type"` // Use VPZoneType* constants
	Low      float64 `json:"low"`
	High     float64 `json:"high"`
	Price    float64 `json:"price"`    // Center price
	Strength float64 `json:"strength"` // 0-1, higher = stronger
	Volume   float64 `json:"volume"`
	IsTarget bool    `json:"is_target"` // True for LVNs (target zones)
}
