// Package volumeprofile provides Volume Profile analysis for trading.
// Volume Profile shows the distribution of traded volume at each price level,
// revealing key support/resistance levels and areas of high/low liquidity.
package volumeprofile

import (
	"math"
	"sort"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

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
	PriceLevels []PriceLevel `json:"price_levels"`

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

// PriceLevel represents volume at a specific price level.
type PriceLevel struct {
	Price     float64 `json:"price"`
	Volume    float64 `json:"volume"`
	VolumePct float64 `json:"volume_pct"` // Percentage of total volume
	BuyVol    float64 `json:"buy_vol"`    // Buy volume (if available)
	SellVol   float64 `json:"sell_vol"`   // Sell volume (if available)
	Delta     float64 `json:"delta"`      // Buy - Sell
}

// Config holds configuration for Volume Profile calculation.
type Config struct {
	// Value Area percentage (default 70%)
	ValueAreaPct float64 `yaml:"value_area_pct"`

	// Number of price levels to divide the range into
	// Higher = more granular, lower = smoother
	NumLevels int `yaml:"num_levels"`

	// Minimum volume percentage for HVN detection
	HVNMinVolumePct float64 `yaml:"hvn_min_volume_pct"`

	// Maximum volume percentage for LVN detection
	LVNMaxVolumePct float64 `yaml:"lvn_max_volume_pct"`

	// Minimum consecutive levels to form a node
	MinNodeLevels int `yaml:"min_node_levels"`

	// Session type: "daily", "weekly", "custom"
	SessionType string `yaml:"session_type"`

	// Custom session duration in hours (for "custom" type)
	SessionHours int `yaml:"session_hours"`
}

// DefaultConfig returns default configuration.
func DefaultConfig() Config {
	return Config{
		ValueAreaPct:    0.70,  // 70% of volume defines Value Area
		NumLevels:       100,   // 100 price levels
		HVNMinVolumePct: 0.02,  // 2% of total volume = HVN
		LVNMaxVolumePct: 0.005, // 0.5% of total volume = LVN
		MinNodeLevels:   3,     // Minimum 3 consecutive levels for a node
		SessionType:     models.SessionTypeDaily,
		SessionHours:    24,
	}
}

// Calculate computes Volume Profile from candle data.
// Uses TPO (Time Price Opportunity) style calculation where each candle
// contributes volume to all price levels it touches.
func Calculate(candles []models.Candle, cfg Config) *VolumeProfile {
	if len(candles) == 0 {
		return nil
	}

	// Find price range
	var high, low float64 = candles[0].High, candles[0].Low
	for _, c := range candles {
		if c.High > high {
			high = c.High
		}
		if c.Low < low {
			low = c.Low
		}
	}

	priceRange := high - low
	if priceRange <= 0 {
		return nil
	}

	// Calculate tick size based on number of levels
	tickSize := priceRange / float64(cfg.NumLevels)
	if tickSize <= 0 {
		tickSize = priceRange / 100
	}

	// Initialize price levels
	levels := make(map[float64]*PriceLevel)
	for i := 0; i <= cfg.NumLevels; i++ {
		price := low + float64(i)*tickSize
		levels[price] = &PriceLevel{Price: price}
	}

	// Distribute volume from each candle to price levels it touches
	var totalVolume float64
	for _, c := range candles {
		candleVolume := c.Volume
		totalVolume += candleVolume

		// Find which levels this candle touches
		candleLow := c.Low
		candleHigh := c.High
		candleRange := candleHigh - candleLow
		if candleRange <= 0 {
			candleRange = tickSize // Doji candle
		}

		// Distribute volume proportionally to levels touched
		for price, level := range levels {
			if price >= candleLow && price <= candleHigh {
				// Volume contribution based on how much of the candle is at this level
				contribution := tickSize / candleRange
				if contribution > 1 {
					contribution = 1
				}
				level.Volume += candleVolume * contribution

				// Estimate buy/sell based on candle direction
				if c.Close > c.Open {
					// Bullish candle - more buy volume
					level.BuyVol += candleVolume * contribution * 0.6
					level.SellVol += candleVolume * contribution * 0.4
				} else {
					// Bearish candle - more sell volume
					level.BuyVol += candleVolume * contribution * 0.4
					level.SellVol += candleVolume * contribution * 0.6
				}
			}
		}
	}

	// Convert map to sorted slice and calculate percentages
	priceLevels := make([]PriceLevel, 0, len(levels))
	for _, level := range levels {
		if level.Volume > 0 {
			level.VolumePct = level.Volume / totalVolume
			level.Delta = level.BuyVol - level.SellVol
			priceLevels = append(priceLevels, *level)
		}
	}

	// Sort by price ascending
	sort.Slice(priceLevels, func(i, j int) bool {
		return priceLevels[i].Price < priceLevels[j].Price
	})

	if len(priceLevels) == 0 {
		return nil
	}

	// Find POC (Point of Control) - price with highest volume
	poc := findPOC(priceLevels)

	// Calculate Value Area (VAH and VAL)
	vah, val := calculateValueArea(priceLevels, poc, cfg.ValueAreaPct, totalVolume)

	// Find HVNs and LVNs
	hvns := findHVNs(priceLevels, totalVolume, cfg)
	lvns := findLVNs(priceLevels, totalVolume, cfg)

	// Calculate actual Value Area percentage
	var vaVolume float64
	for _, level := range priceLevels {
		if level.Price >= val && level.Price <= vah {
			vaVolume += level.Volume
		}
	}
	actualVAPct := vaVolume / totalVolume

	return &VolumeProfile{
		Symbol:       "", // Set by caller
		Timeframe:    "", // Set by caller
		StartTime:    candles[0].Timestamp,
		EndTime:      candles[len(candles)-1].Timestamp,
		POC:          poc,
		VAH:          vah,
		VAL:          val,
		HVNs:         hvns,
		LVNs:         lvns,
		PriceLevels:  priceLevels,
		TotalVolume:  totalVolume,
		ValueAreaPct: actualVAPct,
		PriceRange:   priceRange,
		TickSize:     tickSize,
		LevelCount:   len(priceLevels),
		CandlesUsed:  len(candles),
	}
}

// findPOC finds the Point of Control (price with highest volume).
func findPOC(levels []PriceLevel) float64 {
	var maxVolume float64
	var poc float64

	for _, level := range levels {
		if level.Volume > maxVolume {
			maxVolume = level.Volume
			poc = level.Price
		}
	}

	return poc
}

// calculateValueArea calculates VAH and VAL using the standard algorithm:
// Starting from POC, alternately add the level above or below with higher volume
// until 70% of total volume is included.
func calculateValueArea(levels []PriceLevel, poc float64, targetPct float64, totalVolume float64) (vah, val float64) {
	if len(levels) == 0 {
		return poc, poc
	}

	// Find POC index
	pocIdx := 0
	for i, level := range levels {
		if level.Price == poc {
			pocIdx = i
			break
		}
	}

	// Start with POC
	includedVolume := levels[pocIdx].Volume
	lowIdx := pocIdx
	highIdx := pocIdx

	targetVolume := totalVolume * targetPct

	// Expand outward until we reach target volume
	for includedVolume < targetVolume && (lowIdx > 0 || highIdx < len(levels)-1) {
		// Get volume of next level above and below
		var aboveVol, belowVol float64
		if highIdx < len(levels)-1 {
			aboveVol = levels[highIdx+1].Volume
		}
		if lowIdx > 0 {
			belowVol = levels[lowIdx-1].Volume
		}

		// Add the level with higher volume
		if aboveVol >= belowVol && highIdx < len(levels)-1 {
			highIdx++
			includedVolume += levels[highIdx].Volume
		} else if lowIdx > 0 {
			lowIdx--
			includedVolume += levels[lowIdx].Volume
		} else if highIdx < len(levels)-1 {
			highIdx++
			includedVolume += levels[highIdx].Volume
		}
	}

	return levels[highIdx].Price, levels[lowIdx].Price
}

// findHVNs finds High Volume Nodes - clusters of high volume.
func findHVNs(levels []PriceLevel, totalVolume float64, cfg Config) []VolumeNode {
	if len(levels) == 0 {
		return nil
	}

	// Calculate average volume per level
	avgVolume := totalVolume / float64(len(levels))
	threshold := avgVolume * 1.5 // HVN = 1.5x average

	var hvns []VolumeNode
	var currentNode *VolumeNode
	consecutiveHigh := 0

	for i, level := range levels {
		isHigh := level.Volume >= threshold

		if isHigh {
			consecutiveHigh++
			if currentNode == nil {
				currentNode = &VolumeNode{
					Low:    level.Price,
					High:   level.Price,
					Volume: level.Volume,
				}
			} else {
				currentNode.High = level.Price
				currentNode.Volume += level.Volume
			}
		}

		// End of HVN or end of levels
		if (!isHigh || i == len(levels)-1) && currentNode != nil {
			if consecutiveHigh >= cfg.MinNodeLevels {
				currentNode.Price = (currentNode.Low + currentNode.High) / 2
				currentNode.VolumePct = currentNode.Volume / totalVolume
				currentNode.LevelCount = consecutiveHigh
				currentNode.Strength = math.Min(currentNode.VolumePct/cfg.HVNMinVolumePct, 1.0)
				hvns = append(hvns, *currentNode)
			}
			currentNode = nil
			consecutiveHigh = 0
		}
	}

	// Sort by volume descending
	sort.Slice(hvns, func(i, j int) bool {
		return hvns[i].Volume > hvns[j].Volume
	})

	return hvns
}

// findLVNs finds Low Volume Nodes - gaps/thin volume areas.
func findLVNs(levels []PriceLevel, totalVolume float64, cfg Config) []VolumeNode {
	if len(levels) == 0 {
		return nil
	}

	// Calculate average volume per level
	avgVolume := totalVolume / float64(len(levels))
	threshold := avgVolume * 0.3 // LVN = 0.3x average

	var lvns []VolumeNode
	var currentNode *VolumeNode
	consecutiveLow := 0

	for i, level := range levels {
		isLow := level.Volume <= threshold

		if isLow {
			consecutiveLow++
			if currentNode == nil {
				currentNode = &VolumeNode{
					Low:    level.Price,
					High:   level.Price,
					Volume: level.Volume,
				}
			} else {
				currentNode.High = level.Price
				currentNode.Volume += level.Volume
			}
		}

		// End of LVN or end of levels
		if (!isLow || i == len(levels)-1) && currentNode != nil {
			if consecutiveLow >= cfg.MinNodeLevels {
				currentNode.Price = (currentNode.Low + currentNode.High) / 2
				currentNode.VolumePct = currentNode.Volume / totalVolume
				currentNode.LevelCount = consecutiveLow
				// Strength is inverse for LVN - lower volume = stronger LVN
				currentNode.Strength = math.Min((cfg.LVNMaxVolumePct*float64(consecutiveLow))/currentNode.VolumePct, 1.0)
				lvns = append(lvns, *currentNode)
			}
			currentNode = nil
			consecutiveLow = 0
		}
	}

	// Sort by volume ascending (lowest volume first = strongest LVN)
	sort.Slice(lvns, func(i, j int) bool {
		return lvns[i].Volume < lvns[j].Volume
	})

	return lvns
}

// GetZonesForTrading returns VP levels as trading zones for the watchlist service.
// This replaces liquidation zones with VP-based zones.
func (vp *VolumeProfile) GetZonesForTrading(currentPrice float64) []TradingZone {
	if vp == nil {
		return nil
	}

	var zones []TradingZone

	// POC is always a key level
	zones = append(zones, TradingZone{
		Type:     ZoneTypePOC,
		Low:      vp.POC - vp.TickSize,
		High:     vp.POC + vp.TickSize,
		Price:    vp.POC,
		Strength: 1.0, // POC is strongest
		Volume:   0,   // Will be filled from price levels
	})

	// VAH as resistance
	zones = append(zones, TradingZone{
		Type:     ZoneTypeVAH,
		Low:      vp.VAH - vp.TickSize*2,
		High:     vp.VAH + vp.TickSize*2,
		Price:    vp.VAH,
		Strength: 0.9,
	})

	// VAL as support
	zones = append(zones, TradingZone{
		Type:     ZoneTypeVAL,
		Low:      vp.VAL - vp.TickSize*2,
		High:     vp.VAL + vp.TickSize*2,
		Price:    vp.VAL,
		Strength: 0.9,
	})

	// HVNs as S/R zones
	for _, hvn := range vp.HVNs {
		zoneType := ZoneTypeHVN
		// Determine if it's support or resistance based on current price
		if hvn.Price > currentPrice {
			zoneType = ZoneTypeHVNResistance
		} else {
			zoneType = ZoneTypeHVNSupport
		}

		zones = append(zones, TradingZone{
			Type:     zoneType,
			Low:      hvn.Low,
			High:     hvn.High,
			Price:    hvn.Price,
			Strength: hvn.Strength,
			Volume:   hvn.Volume,
		})
	}

	// LVNs as target zones (price moves fast through these)
	for _, lvn := range vp.LVNs {
		zones = append(zones, TradingZone{
			Type:     ZoneTypeLVN,
			Low:      lvn.Low,
			High:     lvn.High,
			Price:    lvn.Price,
			Strength: lvn.Strength,
			Volume:   lvn.Volume,
			IsTarget: true, // LVNs are targets, not entry zones
		})
	}

	return zones
}

// TradingZone represents a VP-based trading zone.
type TradingZone struct {
	Type     ZoneType `json:"type"`
	Low      float64  `json:"low"`
	High     float64  `json:"high"`
	Price    float64  `json:"price"`    // Center price
	Strength float64  `json:"strength"` // 0-1, higher = stronger
	Volume   float64  `json:"volume"`
	IsTarget bool     `json:"is_target"` // True for LVNs (target zones)
}

// ZoneType identifies the type of VP zone.
type ZoneType string

const (
	ZoneTypePOC           ZoneType = ZoneType(models.VPZoneTypePOC)
	ZoneTypeVAH           ZoneType = ZoneType(models.VPZoneTypeVAH)
	ZoneTypeVAL           ZoneType = ZoneType(models.VPZoneTypeVAL)
	ZoneTypeHVN           ZoneType = ZoneType(models.VPZoneTypeHVN)
	ZoneTypeHVNSupport    ZoneType = ZoneType(models.VPZoneTypeHVNSupport)
	ZoneTypeHVNResistance ZoneType = ZoneType(models.VPZoneTypeHVNResistance)
	ZoneTypeLVN           ZoneType = ZoneType(models.VPZoneTypeLVN)
)

// IsResistance returns true if this zone acts as resistance.
func (z TradingZone) IsResistance() bool {
	return z.Type == ZoneTypeVAH || z.Type == ZoneTypeHVNResistance
}

// IsSupport returns true if this zone acts as support.
func (z TradingZone) IsSupport() bool {
	return z.Type == ZoneTypeVAL || z.Type == ZoneTypeHVNSupport
}

// IsPOC returns true if this is the Point of Control.
func (z TradingZone) IsPOC() bool {
	return z.Type == ZoneTypePOC
}
