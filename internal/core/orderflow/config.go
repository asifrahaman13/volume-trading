// Package orderflow provides algorithms for analyzing orderflow data from Binance aggTrades.
// These algorithms detect reversal patterns based on buy/sell volume at each price level.
package orderflow

import (
	"github.com/asifr/quant-trading/internal/config"
)

// Config holds configuration for all orderflow algorithms.
type Config struct {
	Enabled               bool    `yaml:"enabled"`
	ConfirmationMode      string  `yaml:"confirmation_mode"` // required, boost, filter, independent
	LookbackCandles       int     `yaml:"lookback_candles"`
	MinCombinedScore      float64 `yaml:"min_combined_score"`
	RequireMultipleSignal bool    `yaml:"require_multiple_signals"`

	DeltaExhaustion         DeltaExhaustionConfig         `yaml:"delta_exhaustion"`
	Absorption              AbsorptionConfig              `yaml:"absorption"`
	ImbalanceFlip           ImbalanceFlipConfig           `yaml:"imbalance_flip"`
	VolumeSpikeNoProgress   VolumeSpikeNoProgressConfig   `yaml:"volume_spike_no_progress"`
	StackedImbalanceFailure StackedImbalanceFailureConfig `yaml:"stacked_imbalance_failure"`
	ZoneImbalance           ZoneImbalanceConfig           `yaml:"zone_imbalance"`
}

// DeltaExhaustionConfig holds config for delta exhaustion algorithm.
type DeltaExhaustionConfig struct {
	Enabled              bool    `yaml:"enabled"`
	AggressiveEntry      bool    `yaml:"aggressive_entry"`
	LookbackCandles      int     `yaml:"lookback_candles"`
	MinDeltaThresholdPct float64 `yaml:"min_delta_threshold_pct"`
	PriceStallATRMult    float64 `yaml:"price_stall_atr_mult"`
	BodyRatioMax         float64 `yaml:"body_ratio_max"`
	Weight               float64 `yaml:"weight"`
}

// AbsorptionConfig holds config for absorption algorithm.
type AbsorptionConfig struct {
	Enabled               bool    `yaml:"enabled"`
	AggressiveEntry       bool    `yaml:"aggressive_entry"`
	LookbackCandles       int     `yaml:"lookback_candles"`
	MinVolumeMult         float64 `yaml:"min_volume_mult"`
	AbsorptionZoneTicks   int     `yaml:"absorption_zone_ticks"`
	MinAbsorptionRatio    float64 `yaml:"min_absorption_ratio"`
	OppositeCloseRequired bool    `yaml:"opposite_close_required"`
	RequireFollowThrough  bool    `yaml:"require_follow_through"`  // Require impulsive move after absorption
	FollowThroughCandles  int     `yaml:"follow_through_candles"`  // Number of candles to check for follow-through
	FollowThroughATRMult  float64 `yaml:"follow_through_atr_mult"` // Min move as ATR multiple for follow-through
	Weight                float64 `yaml:"weight"`
}

// ImbalanceFlipConfig holds config for imbalance flip algorithm.
type ImbalanceFlipConfig struct {
	Enabled                bool    `yaml:"enabled"`
	AggressiveEntry        bool    `yaml:"aggressive_entry"`
	LookbackCandles        int     `yaml:"lookback_candles"`
	ImbalanceRatio         float64 `yaml:"imbalance_ratio"`
	MinImbalancesTrend     int     `yaml:"min_imbalances_trend"`
	MinFlipImbalances      int     `yaml:"min_flip_imbalances"`
	StackedImbalanceLevels int     `yaml:"stacked_imbalance_levels"`
	RequireFollowThrough   bool    `yaml:"require_follow_through"`  // Require impulsive move after flip
	FollowThroughCandles   int     `yaml:"follow_through_candles"`  // Number of candles to check for follow-through
	FollowThroughATRMult   float64 `yaml:"follow_through_atr_mult"` // Min move as ATR multiple for follow-through
	Weight                 float64 `yaml:"weight"`
}

// VolumeSpikeNoProgressConfig holds config for volume spike no progress algorithm.
type VolumeSpikeNoProgressConfig struct {
	Enabled          bool    `yaml:"enabled"`
	AggressiveEntry  bool    `yaml:"aggressive_entry"`
	LookbackCandles  int     `yaml:"lookback_candles"`
	VolumeSpikeMult  float64 `yaml:"volume_spike_mult"`
	MaxBodyATRRatio  float64 `yaml:"max_body_atr_ratio"`
	MaxRangeATRRatio float64 `yaml:"max_range_atr_ratio"`
	Weight           float64 `yaml:"weight"`
}

// StackedImbalanceFailureConfig holds config for stacked imbalance failure algorithm.
type StackedImbalanceFailureConfig struct {
	Enabled              bool    `yaml:"enabled"`
	AggressiveEntry      bool    `yaml:"aggressive_entry"`
	MinStackedLevels     int     `yaml:"min_stacked_levels"`
	ImbalanceRatio       float64 `yaml:"imbalance_ratio"`
	FailureCandles       int     `yaml:"failure_candles"`
	FailureATRMult       float64 `yaml:"failure_atr_mult"`
	RequireFollowThrough bool    `yaml:"require_follow_through"`  // Require impulsive move after failure
	FollowThroughCandles int     `yaml:"follow_through_candles"`  // Number of candles to check for follow-through
	FollowThroughATRMult float64 `yaml:"follow_through_atr_mult"` // Min move as ATR multiple for follow-through
	Weight               float64 `yaml:"weight"`
}

// ZoneImbalanceConfig holds config for zone imbalance confirmation algorithm.
// This is the TEXTBOOK setup - checking for imbalances at a liquidation zone
// that confirm the HTF direction.
type ZoneImbalanceConfig struct {
	Enabled                  bool    `yaml:"enabled"`
	AggressiveEntry          bool    `yaml:"aggressive_entry"`
	LookbackCandles          int     `yaml:"lookback_candles"`           // How many recent candles to check at the zone
	ImbalanceRatio           float64 `yaml:"imbalance_ratio"`            // Ratio for imbalance detection (e.g., 3.0 = 3:1)
	MinImbalances            int     `yaml:"min_imbalances"`             // Minimum imbalances needed to confirm
	RequireDeltaConfirmation bool    `yaml:"require_delta_confirmation"` // Also require delta to confirm direction
	Weight                   float64 `yaml:"weight"`
}

// DefaultConfig returns a default configuration.
func DefaultConfig() Config {
	return Config{
		Enabled:               true,
		ConfirmationMode:      "boost",
		LookbackCandles:       50, // Total candles to fetch
		MinCombinedScore:      2.0,
		RequireMultipleSignal: false,

		DeltaExhaustion: DeltaExhaustionConfig{
			Enabled:              true,
			AggressiveEntry:      true,
			LookbackCandles:      12, // 12 candles to see trend develop
			MinDeltaThresholdPct: 60,
			PriceStallATRMult:    0.3,
			BodyRatioMax:         0.4,
			Weight:               1.0,
		},
		Absorption: AbsorptionConfig{
			Enabled:               true,
			AggressiveEntry:       true,
			LookbackCandles:       10, // 10 candles for volume average
			MinVolumeMult:         1.5,
			AbsorptionZoneTicks:   3,
			MinAbsorptionRatio:    0.3,
			OppositeCloseRequired: true,
			RequireFollowThrough:  true, // Require follow-through by default
			FollowThroughCandles:  2,    // Check next 2 candles
			FollowThroughATRMult:  0.3,  // Need 0.3 ATR move in expected direction
			Weight:                1.5,
		},
		ImbalanceFlip: ImbalanceFlipConfig{
			Enabled:                true,
			AggressiveEntry:        true,
			LookbackCandles:        12, // 12 candles to see imbalance pattern
			ImbalanceRatio:         3.0,
			MinImbalancesTrend:     3,
			MinFlipImbalances:      2,
			StackedImbalanceLevels: 3,
			RequireFollowThrough:   true, // Require follow-through by default
			FollowThroughCandles:   2,    // Check next 2 candles
			FollowThroughATRMult:   0.3,  // Need 0.3 ATR move in expected direction
			Weight:                 1.2,
		},
		VolumeSpikeNoProgress: VolumeSpikeNoProgressConfig{
			Enabled:          true,
			AggressiveEntry:  true,
			LookbackCandles:  20, // 20 candles for reliable volume average
			VolumeSpikeMult:  2.0,
			MaxBodyATRRatio:  0.3,
			MaxRangeATRRatio: 0.5,
			Weight:           1.3,
		},
		StackedImbalanceFailure: StackedImbalanceFailureConfig{
			Enabled:              true,
			AggressiveEntry:      true,
			MinStackedLevels:     3,
			ImbalanceRatio:       3.0,
			FailureCandles:       3, // 3 candles to confirm failure
			FailureATRMult:       0.5,
			RequireFollowThrough: true, // Require follow-through by default
			FollowThroughCandles: 2,    // Check next 2 candles
			FollowThroughATRMult: 0.3,  // Need 0.3 ATR move in expected direction
			Weight:               1.5,
		},
		ZoneImbalance: ZoneImbalanceConfig{
			Enabled:                  true,
			AggressiveEntry:          true,
			LookbackCandles:          3,   // Check last 3 candles at the zone
			ImbalanceRatio:           3.0, // 3:1 ratio for imbalance
			MinImbalances:            2,   // Need at least 2 imbalances
			RequireDeltaConfirmation: false,
			Weight:                   2.0, // High weight - this is the textbook setup
		},
	}
}

// ConfigFromYAML converts config.OrderflowConfig to orderflow.Config.
func ConfigFromYAML(cfg config.OrderflowConfig) Config {
	return Config{
		Enabled:               cfg.Enabled,
		ConfirmationMode:      cfg.ConfirmationMode,
		LookbackCandles:       cfg.LookbackCandles,
		MinCombinedScore:      cfg.MinCombinedScore,
		RequireMultipleSignal: cfg.RequireMultipleSignals,

		DeltaExhaustion: DeltaExhaustionConfig{
			Enabled:              cfg.DeltaExhaustion.Enabled,
			AggressiveEntry:      cfg.DeltaExhaustion.AggressiveEntry,
			LookbackCandles:      cfg.DeltaExhaustion.LookbackCandles,
			MinDeltaThresholdPct: cfg.DeltaExhaustion.MinDeltaThresholdPct,
			PriceStallATRMult:    cfg.DeltaExhaustion.PriceStallATRMult,
			BodyRatioMax:         cfg.DeltaExhaustion.BodyRatioMax,
			Weight:               cfg.DeltaExhaustion.Weight,
		},
		Absorption: AbsorptionConfig{
			Enabled:               cfg.Absorption.Enabled,
			AggressiveEntry:       cfg.Absorption.AggressiveEntry,
			LookbackCandles:       cfg.Absorption.LookbackCandles,
			MinVolumeMult:         cfg.Absorption.MinVolumeMult,
			AbsorptionZoneTicks:   cfg.Absorption.AbsorptionZoneTicks,
			MinAbsorptionRatio:    cfg.Absorption.MinAbsorptionRatio,
			OppositeCloseRequired: cfg.Absorption.OppositeCloseRequired,
			RequireFollowThrough:  cfg.Absorption.RequireFollowThrough,
			FollowThroughCandles:  cfg.Absorption.FollowThroughCandles,
			FollowThroughATRMult:  cfg.Absorption.FollowThroughATRMult,
			Weight:                cfg.Absorption.Weight,
		},
		ImbalanceFlip: ImbalanceFlipConfig{
			Enabled:                cfg.ImbalanceFlip.Enabled,
			AggressiveEntry:        cfg.ImbalanceFlip.AggressiveEntry,
			LookbackCandles:        cfg.ImbalanceFlip.LookbackCandles,
			ImbalanceRatio:         cfg.ImbalanceFlip.ImbalanceRatio,
			MinImbalancesTrend:     cfg.ImbalanceFlip.MinImbalancesTrend,
			MinFlipImbalances:      cfg.ImbalanceFlip.MinFlipImbalances,
			StackedImbalanceLevels: cfg.ImbalanceFlip.StackedImbalanceLevels,
			RequireFollowThrough:   cfg.ImbalanceFlip.RequireFollowThrough,
			FollowThroughCandles:   cfg.ImbalanceFlip.FollowThroughCandles,
			FollowThroughATRMult:   cfg.ImbalanceFlip.FollowThroughATRMult,
			Weight:                 cfg.ImbalanceFlip.Weight,
		},
		VolumeSpikeNoProgress: VolumeSpikeNoProgressConfig{
			Enabled:          cfg.VolumeSpikeNoProgress.Enabled,
			AggressiveEntry:  cfg.VolumeSpikeNoProgress.AggressiveEntry,
			LookbackCandles:  cfg.VolumeSpikeNoProgress.LookbackCandles,
			VolumeSpikeMult:  cfg.VolumeSpikeNoProgress.VolumeSpikeMult,
			MaxBodyATRRatio:  cfg.VolumeSpikeNoProgress.MaxBodyATRRatio,
			MaxRangeATRRatio: cfg.VolumeSpikeNoProgress.MaxRangeATRRatio,
			Weight:           cfg.VolumeSpikeNoProgress.Weight,
		},
		StackedImbalanceFailure: StackedImbalanceFailureConfig{
			Enabled:              cfg.StackedImbalanceFailure.Enabled,
			AggressiveEntry:      cfg.StackedImbalanceFailure.AggressiveEntry,
			MinStackedLevels:     cfg.StackedImbalanceFailure.MinStackedLevels,
			ImbalanceRatio:       cfg.StackedImbalanceFailure.ImbalanceRatio,
			FailureCandles:       cfg.StackedImbalanceFailure.FailureCandles,
			FailureATRMult:       cfg.StackedImbalanceFailure.FailureATRMult,
			RequireFollowThrough: cfg.StackedImbalanceFailure.RequireFollowThrough,
			FollowThroughCandles: cfg.StackedImbalanceFailure.FollowThroughCandles,
			FollowThroughATRMult: cfg.StackedImbalanceFailure.FollowThroughATRMult,
			Weight:               cfg.StackedImbalanceFailure.Weight,
		},
		ZoneImbalance: ZoneImbalanceConfig{
			Enabled:                  cfg.ZoneImbalance.Enabled,
			AggressiveEntry:          cfg.ZoneImbalance.AggressiveEntry,
			LookbackCandles:          cfg.ZoneImbalance.LookbackCandles,
			ImbalanceRatio:           cfg.ZoneImbalance.ImbalanceRatio,
			MinImbalances:            cfg.ZoneImbalance.MinImbalances,
			RequireDeltaConfirmation: cfg.ZoneImbalance.RequireDeltaConfirmation,
			Weight:                   cfg.ZoneImbalance.Weight,
		},
	}
}
