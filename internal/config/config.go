// Package config handles configuration loading from YAML and environment variables.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

// Telegram configuration defaults
const (
	DefaultTelegramSessionFile      = "secret/telegram_session.json"
	DefaultTelegramChartBaseURL     = "http://localhost:3000"
	DefaultTelegramHTFChartCandles  = 200
	DefaultTelegramWatchlistCandles = 200
	DefaultTelegramLTFChartCandles  = 100
)

// Config represents the complete application configuration.
type Config struct {
	Redis          RedisConfig          `yaml:"redis"`
	HTTP           HTTPConfig           `yaml:"http"`
	Binance        BinanceConfig        `yaml:"binance"`
	PositionLimits PositionLimitsConfig `yaml:"position_limits"`
	RiskManagement RiskManagementConfig `yaml:"risk_management"`
	Strategy       StrategyConfig       `yaml:"strategy"`
	OrderManager   OrderManagerConfig   `yaml:"order_manager"`
	Exchanges      MultiExchangeConfig  `yaml:"exchanges"`
	Logging        LoggingConfig        `yaml:"logging"`
	Market         MarketConfig         `yaml:"market"`
	Telegram       TelegramConfig       `yaml:"-"` // Loaded from env vars only
	VolumeProfile  *VolumeProfileConfig `yaml:"volume_profile,omitempty"`
}

// PositionLimitsConfig holds position limit settings shared across all services.
type PositionLimitsConfig struct {
	MaxOpenPositions int `yaml:"max_open_positions"` // Max concurrent positions (0 = unlimited)
}

// RedisConfig holds Redis connection and analysis parameters.
type RedisConfig struct {
	Host                     string  `yaml:"host"`
	PortStr                  string  `yaml:"port"` // String to support env var expansion
	Port                     int     `yaml:"-"`    // Actual port (set after expansion)
	DB                       int     `yaml:"db"`
	Username                 *string `yaml:"username"`
	Password                 *string `yaml:"password"`
	KeyPrefix                string  `yaml:"key_prefix"`
	TLS                      bool    `yaml:"tls"` // Enable TLS for cloud Redis
	DirectionTTL             int     `yaml:"direction_ttl"`
	LiquidationTTL           int     `yaml:"liquidation_ttl"`
	AnalysisIntervalSeconds  int     `yaml:"analysis_interval_seconds"`
	ExecutionIntervalSeconds int     `yaml:"execution_interval_seconds"`
	WatcherIntervalSeconds   int     `yaml:"watcher_interval_seconds"` // Watcher service interval
	AnalysisTimeframe        string  `yaml:"analysis_timeframe"`
	MaxCandles               int     `yaml:"max_candles"`          // Max candles to fetch for analysis
	SwingPointLookback       int     `yaml:"swing_point_lookback"` // Swing point lookback for liquidation zones
	MaxWorkers               int     `yaml:"max_workers"`

	// Legacy config fields (kept for backward compatibility with YAML files)
	MinSwingsRequired           int     `yaml:"min_swings_required"`
	SubsequenceThresholdPct     float64 `yaml:"subsequence_threshold_pct"`
	TiebreakerDeltaThresholdPct float64 `yaml:"tiebreaker_delta_threshold_pct"`
	ManipulationFilterEnabled   bool    `yaml:"manipulation_filter_enabled"`
	ManipulationWickThreshold   float64 `yaml:"manipulation_wick_threshold"`
	ManipulationATRMultiplier   float64 `yaml:"manipulation_atr_multiplier"`
	ATRSwingValidation          bool    `yaml:"atr_swing_validation"`
	ATRSwingMultiplier          float64 `yaml:"atr_swing_multiplier"`
	ATRSwingPeriod              int     `yaml:"atr_swing_period"`
	LiquidityMode               string  `yaml:"liquidity_mode"`
	RangedMaxResistanceZones    int     `yaml:"ranged_max_resistance_zones"`
	RangedMaxSupportZones       int     `yaml:"ranged_max_support_zones"`
	BullishMaxSupportZones      int     `yaml:"bullish_max_support_zones"`
	BearishMaxResistanceZones   int     `yaml:"bearish_max_resistance_zones"`
}

// VolumeProfileConfig holds Volume Profile service configuration.
type VolumeProfileConfig struct {
	Enabled         bool                    `yaml:"enabled"`
	Timeframe       string                  `yaml:"timeframe"`          // Legacy: Timeframe for VP calculation (e.g., "5m")
	TTL             int                     `yaml:"ttl"`                // Cache TTL in seconds
	MaxCandles      int                     `yaml:"max_candles"`        // Legacy: Candles to fetch for VP calculation
	ValueAreaPct    float64                 `yaml:"value_area_pct"`     // Value Area percentage (default 0.70)
	NumLevels       int                     `yaml:"num_levels"`         // Number of price levels
	HVNMinVolumePct float64                 `yaml:"hvn_min_volume_pct"` // Minimum volume % for HVN
	LVNMaxVolumePct float64                 `yaml:"lvn_max_volume_pct"` // Maximum volume % for LVN
	MinNodeLevels   int                     `yaml:"min_node_levels"`    // Minimum consecutive levels for a node
	SessionType     string                  `yaml:"session_type"`       // Legacy: "daily", "weekly", "custom"
	SessionHours    int                     `yaml:"session_hours"`      // For custom session type
	Timeframes      []VolumeProfileTFConfig `yaml:"timeframes"`         // Multiple timeframe configs

	// VP Type: "structure" (Order Block based) or "session" (trading session based)
	// - structure: Builds VP from consolidation before impulsive moves (good for swing/scalping)
	// - session: Builds VP for each trading session (Asia, London, NY) - good for intraday
	VPType string `yaml:"vp_type"` // "structure" or "session" (default: "structure")

	// Session-based VP settings (when vp_type = "session")
	SessionVPEnabled    *bool               `yaml:"session_vp_enabled"`    // Enable session-based VP
	SessionDefinitions  []SessionDefinition `yaml:"session_definitions"`   // Custom session definitions
	SessionLookbackDays int                 `yaml:"session_lookback_days"` // Days to look back for session VP (default: 5)
	SessionTimeframe    string              `yaml:"session_timeframe"`     // Timeframe for session VP candles (default: "5m")
	SessionBuildMinutes string              `yaml:"session_build_minutes"` // Minutes from session start to build VP: number (e.g., "60") or "full" (default: "full")

	// Structure-based VP settings (consolidation → impulsive move)
	StructureVPEnabled             *bool   `yaml:"structure_vp_enabled"`             // Enable structure-based VP detection
	StructureLookbackH             int     `yaml:"structure_lookback_h"`             // Hours to look back for structures (default: 72)
	StructureTimeframe             string  `yaml:"structure_timeframe"`              // Timeframe for structure detection (default: "5m")
	StructureMinStrength           float64 `yaml:"structure_min_strength"`           // Minimum OB strength/displacement (default: 1.5)
	StructureConsolidationLookback int     `yaml:"structure_consolidation_lookback"` // Candles to look back for consolidation start (default: 15)
	StructureMinCandles            int     `yaml:"structure_min_candles"`            // Minimum candles in structure to be valid (default: 5)
	StructureNumLevels             int     `yaml:"structure_num_levels"`             // Number of price levels for structure VP (default: 80)
	StructureMinImpulsive          int     `yaml:"structure_min_impulsive"`          // Minimum impulsive candles in move (default: 3)
	StructureMaxOpposite           int     `yaml:"structure_max_opposite"`           // Max opposite candles in impulsive move (default: 1)
	StructurePOCPositionPct        float64 `yaml:"structure_poc_position_pct"`       // POC must be in top/bottom X% of range (default: 0.30 = 30%)
	StructurePOCShiftPct           float64 `yaml:"structure_poc_shift_pct"`          // POC shift threshold as % of range (default: 0.05 = 5%)
	StructureMinConsolidation      int     `yaml:"structure_min_consolidation"`      // Minimum candles before OB for valid setup (default: 20)
}

// SessionDefinition defines a trading session with start/end times in UTC.
type SessionDefinition struct {
	Name      string `yaml:"name"`       // Session name (e.g., "Asia", "London", "NY")
	StartHour int    `yaml:"start_hour"` // Start hour in UTC (0-23)
	EndHour   int    `yaml:"end_hour"`   // End hour in UTC (0-23)
	Enabled   bool   `yaml:"enabled"`    // Whether this session is enabled
}

// VolumeProfileTFConfig holds configuration for a single VP timeframe.
type VolumeProfileTFConfig struct {
	Name        string `yaml:"name"`         // Display name (e.g., "1h", "4h", "daily")
	CandleTF    string `yaml:"candle_tf"`    // Candle timeframe to fetch (e.g., "5m")
	Candles     int    `yaml:"candles"`      // Number of candles to fetch
	SessionType string `yaml:"session_type"` // Session type for this timeframe
}

// HTTPConfig holds HTTP client connection pool settings.
type HTTPConfig struct {
	MaxIdleConns        int `yaml:"max_idle_conns"`          // Total max idle connections (default: 1000)
	MaxIdleConnsPerHost int `yaml:"max_idle_conns_per_host"` // Max idle connections per host (default: 500)
	MaxConnsPerHost     int `yaml:"max_conns_per_host"`      // Max total connections per host (default: 500)
	IdleConnTimeoutSecs int `yaml:"idle_conn_timeout_secs"`  // Idle connection timeout in seconds (default: 90)
	RequestTimeoutSecs  int `yaml:"request_timeout_secs"`    // Request timeout in seconds (default: 90)
}

// BinanceConfig holds Binance-specific API configuration.
type BinanceConfig struct {
	RateLimitPerSec     float64 `yaml:"rate_limit_per_sec"`      // Requests per second (default: 10, Binance allows 20)
	MaxConcurrentReqs   int     `yaml:"max_concurrent_reqs"`     // Max concurrent requests (default: 5)
	RequestTimeoutSecs  int     `yaml:"request_timeout_secs"`    // Request timeout in seconds (default: 10)
	MaxIdleConnsPerHost int     `yaml:"max_idle_conns_per_host"` // Max idle connections (default: 20)
}

// GetBinanceConfigWithDefaults returns Binance config with sensible defaults.
func (c *Config) GetBinanceConfigWithDefaults() BinanceConfig {
	cfg := c.Binance
	if cfg.RateLimitPerSec == 0 {
		cfg.RateLimitPerSec = 7 // Binance allows 10, use 7 for safety
	}
	if cfg.MaxConcurrentReqs == 0 {
		cfg.MaxConcurrentReqs = 5
	}
	if cfg.RequestTimeoutSecs == 0 {
		cfg.RequestTimeoutSecs = 10
	}
	if cfg.MaxIdleConnsPerHost == 0 {
		cfg.MaxIdleConnsPerHost = 20
	}
	return cfg
}

// GetHTTPConfigWithDefaults returns HTTP config with sensible defaults.
func (c *Config) GetHTTPConfigWithDefaults() HTTPConfig {
	cfg := c.HTTP
	if cfg.MaxIdleConns == 0 {
		cfg.MaxIdleConns = 1000
	}
	if cfg.MaxIdleConnsPerHost == 0 {
		cfg.MaxIdleConnsPerHost = 500
	}
	if cfg.MaxConnsPerHost == 0 {
		cfg.MaxConnsPerHost = 500
	}
	if cfg.IdleConnTimeoutSecs == 0 {
		cfg.IdleConnTimeoutSecs = 90
	}
	if cfg.RequestTimeoutSecs == 0 {
		cfg.RequestTimeoutSecs = 90
	}
	return cfg
}

// PatternConfigs holds configuration for different pattern types.
type PatternConfigs struct {
	VolumeRejection VolumeRejectionPatternConfig `yaml:"volume_rejection"`
	StructureBreak  PatternConfig                `yaml:"structure_break"`
	LiquiditySweep  PatternConfig                `yaml:"liquidity_sweep"`
}

// PatternConfig holds configuration for a single pattern type.
type PatternConfig struct {
	Enabled         bool   `yaml:"enabled"`          // Master toggle for this pattern
	Name            string `yaml:"name"`             // Display name for the pattern
	Priority        int    `yaml:"priority"`         // Lower number = higher priority
	AggressiveEntry bool   `yaml:"aggressive_entry"` // If true, enter immediately without LTF confirmation
	MaxAgeCandles   int    `yaml:"max_age_candles"`  // Max age of pattern for aggressive entry
}

// VolumeRejectionPatternConfig holds configuration for volume rejection pattern.
type VolumeRejectionPatternConfig struct {
	Enabled         bool   `yaml:"enabled"`          // Master toggle for this pattern
	Name            string `yaml:"name"`             // Display name for the pattern
	Priority        int    `yaml:"priority"`         // Lower number = higher priority
	AggressiveEntry bool   `yaml:"aggressive_entry"` // If true, enter immediately without LTF confirmation
	MaxAgeCandles   int    `yaml:"max_age_candles"`  // Max age of pattern for aggressive entry

	// Volume Rejection specific settings
	RejectionVolumeMult    float64 `yaml:"rejection_volume_mult"`     // Volume multiplier for rejection candle (2.0 = 2x avg)
	RejectionMinWickPct    float64 `yaml:"rejection_min_wick_pct"`    // Min wick % for rejection candle (0.30 = 30%)
	ConfirmationVolumeMult float64 `yaml:"confirmation_volume_mult"`  // Volume multiplier for confirmation candle (1.5 = 1.5x avg)
	ConfirmationMinBodyPct float64 `yaml:"confirmation_min_body_pct"` // Min body % for confirmation candle (0.80 = 80%)
	ConfirmationLookback   int     `yaml:"confirmation_lookback"`     // Max candles to look for confirmation after rejection
	VolumeAvgPeriod        int     `yaml:"volume_avg_period"`         // Number of candles to calculate average volume
}

// RiskManagementConfig holds risk management parameters.
type RiskManagementConfig struct {
	// Position sizing
	Leverage int `yaml:"leverage"` // Default leverage for position sizing

	// Risk-based position sizing (professional approach)
	MaxRiskPerTradePct float64 `yaml:"max_risk_per_trade_pct"` // Max risk per trade as % of account equity (e.g., 1.0 = 1%)
	MaxPositionPct     float64 `yaml:"max_position_pct"`       // Max position size as % of equity (e.g., 0.95 = 95%)

	// TP calculation using liquidity targets
	MinRiskRewardRatio float64 `yaml:"min_risk_reward_ratio"` // Minimum R:R to take trade
	MinSLDistancePct   float64 `yaml:"min_sl_distance_pct"`   // Min SL distance (skip if too tight)
	MaxTPDistancePct   float64 `yaml:"max_tp_distance_pct"`   // Max TP distance (0 = no limit)
	TradingFeePercent  float64 `yaml:"trading_fee_percent"`   // Trading fee for net profit calc
	SLBufferPercent    float64 `yaml:"sl_buffer_percent"`     // Buffer beyond swing point for SL
}

// StrategyConfig holds strategy parameters.
type StrategyConfig struct {
	Liquidation       LiquidationStrategyConfig `yaml:"liquidation"`
	StrategyExecution StrategyExecutionConfig   `yaml:"strategy_execution"`
	Watcher           WatcherConfig             `yaml:"watcher"`
}

// OrderManagerConfig holds settings for cancelling stale open orders.
type OrderManagerConfig struct {
	Enabled            bool `yaml:"enabled"`
	IntervalMinutes    int  `yaml:"interval_minutes"`
	CancelAfterMinutes int  `yaml:"cancel_after_minutes"`
	MaxPages           int  `yaml:"max_pages"`
	PageSize           int  `yaml:"page_size"`
	MaxWorkers         int  `yaml:"max_workers"` // Worker pool size for parallel processing

	// Trailing Stop Loss Configuration
	TrailingSL TrailingStopLossConfig `yaml:"trailing_sl"`
}

// TrailingStopLossConfig holds trailing stop loss settings.
type TrailingStopLossConfig struct {
	Enabled bool `yaml:"enabled"` // Enable/disable trailing SL feature

	// Timeframe for candle analysis (e.g., "5m", "15m")
	Timeframe string `yaml:"timeframe"`

	// Number of candles to fetch for analysis
	CandleLookback int `yaml:"candle_lookback"`

	// Dynamic SL tiers based on SL distance percentage
	// Used for: breakeven moves and max TP payout
	// Note: activation_sl_multiple is no longer used (CHOCH exit replaces swing trailing)
	SLTiers []models.TrailingSLTier `yaml:"sl_tiers"`

	// Partial profit taking configuration
	PartialProfit PartialProfitConfig `yaml:"partial_profit"`

	// CHOCH-based exit strategy
	CHOCHExit CHOCHExitConfig `yaml:"choch_exit"`
}

// CHOCHExitConfig holds configuration for CHOCH exit strategy.
// Activation threshold is controlled by sl_tiers.activation_sl_multiple.
type CHOCHExitConfig struct {
	// Enable/disable CHOCH exit strategy
	Enabled bool `yaml:"enabled"`

	// Timeframe for candle analysis (should match trailing_sl timeframe)
	Timeframe string `yaml:"timeframe"`

	// Number of candles to fetch for BOS chain analysis
	CandleLookback int `yaml:"candle_lookback"`

	// Swing lookback for BOS validation (BOS candle must be a valid swing point)
	// Set to 0 to disable swing validation
	SwingLookback int `yaml:"swing_lookback"`
}

// PartialProfitConfig holds configuration for partial profit taking.
type PartialProfitConfig struct {
	Enabled bool                `yaml:"enabled"` // Enable/disable partial profit taking
	Tiers   []PartialProfitTier `yaml:"tiers"`   // Partial profit tiers
}

// PartialProfitTier defines a single partial profit taking level.
type PartialProfitTier struct {
	// Minimum R:R multiple to trigger this tier (e.g., 2.0 = 2R)
	MinRRMultiple float64 `yaml:"min_rr_multiple"`
	// Minimum profit percentage (price move) to trigger (e.g., 2.0 = 2%)
	MinProfitPct float64 `yaml:"min_profit_pct"`
	// Percentage of position to close (e.g., 0.4 = 40%)
	ClosePercent float64 `yaml:"close_percent"`
}

// GetTierForSLDistance returns the appropriate trailing SL tier based on the SL distance percentage.
// Returns nil if no matching tier is found.
func (c *TrailingStopLossConfig) GetTierForSLDistance(slDistancePct float64) *models.TrailingSLTier {
	for i := range c.SLTiers {
		if slDistancePct <= c.SLTiers[i].MaxSLDistancePct {
			return &c.SLTiers[i]
		}
	}
	// If no tier matches, return the last tier as fallback (if exists)
	if len(c.SLTiers) > 0 {
		return &c.SLTiers[len(c.SLTiers)-1]
	}
	return nil
}

// LiquidationStrategyConfig holds liquidation zone settings.
type LiquidationStrategyConfig struct {
	ZoneTolerance      float64 `yaml:"zone_tolerance"`
	FibRetracementLow  float64 `yaml:"fib_retracement_low"`
	FibRetracementHigh float64 `yaml:"fib_retracement_high"`

	// Worker pool configuration
	MaxWorkers int `yaml:"max_workers"`

	// Zone Type Toggles - enable/disable each zone detection method
	OrderBlockZonesEnabled bool `yaml:"order_block_zones_enabled"` // HTF Order Block zones
	FVGZonesEnabled        bool `yaml:"fvg_zones_enabled"`         // HTF Fair Value Gap zones
	SwingZonesEnabled      bool `yaml:"swing_zones_enabled"`       // Swing-based zones for ranged markets
	EQHLZonesEnabled       bool `yaml:"eqhl_zones_enabled"`        // Equal Highs/Lows liquidity zones

	// Order Block settings for HTF zone detection
	OrderBlockMinImpulsive      int     `yaml:"order_block_min_impulsive"`        // Minimum impulsive candles in the move
	OrderBlockMaxLookback       int     `yaml:"order_block_max_lookback"`         // Maximum candles to look back for OB
	OrderBlockDisplacementMult  float64 `yaml:"order_block_displacement_mult"`    // Displacement multiplier
	OrderBlockMaxOppositeInMove int     `yaml:"order_block_max_opposite_in_move"` // Max opposite candles allowed within impulsive move
	OrderBlockATRPeriod         int     `yaml:"order_block_atr_period"`           // ATR period for zone selection (default: 14)
	OrderBlockATRMultiplier     float64 `yaml:"order_block_atr_multiplier"`       // If candle range > ATR * this, use body (default: 0.5)

	// FVG settings for HTF zone detection
	FVGMinGapATRPct float64 `yaml:"fvg_min_gap_atr_pct"` // Minimum gap size as % of ATR

	// Equal Highs/Lows settings
	EQHLMinCandles        int     `yaml:"eqhl_min_candles"`         // Minimum candles with equal highs/lows (default: 3)
	EQHLTolerance         float64 `yaml:"eqhl_tolerance"`           // Price tolerance for "equal" (default: 0.001 = 0.1%)
	EQHLZoneBuffer        float64 `yaml:"eqhl_zone_buffer"`         // Buffer above/below equal level (default: 0.02 = 2%)
	EQHLLookbackWindow    int     `yaml:"eqhl_lookback_window"`     // How many candles to look back for matching highs/lows (default: 50)
	EQHLSkipRecentCandles int     `yaml:"eqhl_skip_recent_candles"` // Skip this many recent candles when searching (default: 10)
}

// StrategyExecutionConfig holds execution settings.
type StrategyExecutionConfig struct {
	Enabled              bool `yaml:"enabled"`
	ExecutionEnabled     bool `yaml:"execution_enabled"` // If false, skip order placement (dry run mode)
	DryRun               bool `yaml:"dry_run"`           // If true, only log stats without Binance API calls
	RequireVerifiedZones bool `yaml:"require_verified_zones"`
	TradeBullishMarkets  bool `yaml:"trade_bullish_markets"`
	TradeBearishMarkets  bool `yaml:"trade_bearish_markets"`
	TradeRangedMarkets   bool `yaml:"trade_ranged_markets"`

	// Zone source: "liquidation" (default) or "volumeprofile"
	ZoneSource string `yaml:"zone_source"`

	// Session-based breakout trading: only watch VAH/VAL levels (ignore POC, HVN, LVN)
	// Set to true for intraday session-based breakout trading
	BreakoutModeVAHVALOnly bool `yaml:"breakout_mode_vah_val_only"`

	// Worker pool configuration
	MaxWorkers int `yaml:"max_workers"`

	FVGZonesEnabled                  bool    `yaml:"fvg_zones_enabled"`  // Used by liquidation service
	FVGATRMultiplier                 float64 `yaml:"fvg_atr_multiplier"` // Used by liquidation service
	FVGATRPeriod                     int     `yaml:"fvg_atr_period"`     // Used by liquidation service
	CHOCHTimeframe                   string  `yaml:"choch_timeframe"`
	CHOCHAnalysisCandles             int     `yaml:"choch_analysis_candles"`
	CHOCHSwingLookback               int     `yaml:"choch_swing_lookback"`           // Also used for BOS swing validation
	CHOCHInternalRetracementPct      float64 `yaml:"choch_internal_retracement_pct"` // Min retracement % for valid internal level (0.5 = 50%)
	CHOCHRequireLiquidationZoneTouch bool    `yaml:"choch_require_liquidation_zone_touch"`
	CHOCHPOIZoneFibLevel             float64 `yaml:"choch_poi_zone_fib_level"` // POI Zone Fibonacci level (0.382 = 38.2%)

	// ============================================
	// Age Validation Settings
	// ============================================
	// CHOCH Structure Break: Max candles from present candle to breaking candle (legacy fallback)
	CHOCHMaxAgeCandles int `yaml:"choch_max_age_candles"`
	// FVG: Max candles AFTER the CHOCH breaking candle (FVG before breaking candle is fine)
	FVGMaxAgeAfterCHOCHCandles int `yaml:"fvg_max_age_after_choch_candles"`
	// FVG: Max candles from CURRENT candle (absolute limit)
	FVGMaxAgeCandles int `yaml:"fvg_max_age_candles"`
	// Order Block: Max candles AFTER the CHOCH breaking candle (OB before breaking candle is fine)
	OrderBlockMaxAgeAfterCHOCHCandles int `yaml:"order_block_max_age_after_choch_candles"`
	// Order Block: Max candles from CURRENT candle (absolute limit)
	OrderBlockMaxAgeCandles int `yaml:"order_block_max_age_candles"`

	// **CHOCH Algorithm 2: Liquidity Sweep**
	// Detects when price sweeps liquidity above/below a BOS level and rejects with a wick.
	// For bearish: wick goes above BOS high, closes below BOS high
	// For bullish: wick goes below BOS low, closes above BOS low
	// Uses the same CHOCHSwingLookback setting as Algorithm 1
	CHOCHExhaustionEnabled        bool    `yaml:"choch_exhaustion_enabled"`
	CHOCHLiquiditySweepMinWickPct float64 `yaml:"choch_liquidity_sweep_min_wick_pct"` // Minimum wick % for liquidity sweep (default: 0.40)

	// Pattern-specific configurations
	Patterns PatternConfigs `yaml:"patterns"`

	// Order Block Entry Configuration
	// Order Block = Last opposite candle before violent move (displacement)
	OrderBlockEnabled           bool    `yaml:"order_block_enabled"`
	OrderBlockEntryLevelPct     float64 `yaml:"order_block_entry_level_pct"`      // Entry level within OB (0.5 = 50% mitigation)
	OrderBlockMinImpulsive      int     `yaml:"order_block_min_impulsive"`        // Minimum impulsive candles in the move
	OrderBlockMaxLookback       int     `yaml:"order_block_max_lookback"`         // Maximum candles to look back for OB
	OrderBlockDisplacementMult  float64 `yaml:"order_block_displacement_mult"`    // Displacement must be >= this * OB body
	OrderBlockMaxOppositeInMove int     `yaml:"order_block_max_opposite_in_move"` // Max opposite candles allowed within impulsive move
	OrderBlockATRPeriod         int     `yaml:"order_block_atr_period"`           // ATR period for zone selection (default: 14)
	OrderBlockATRMultiplier     float64 `yaml:"order_block_atr_multiplier"`       // If candle range > ATR * this, use body (default: 0.5)

	// Fair Value Gap Entry Configuration
	FVGEnabled       bool    `yaml:"fvg_enabled"`
	FVGEntryLevelPct float64 `yaml:"fvg_entry_level_pct"` // Entry level within FVG (0.1 = 10% from gap bottom)
	FVGMinGapATRPct  float64 `yaml:"fvg_min_gap_atr_pct"` // Minimum gap size as % of ATR (0.30 = 30%)
	FVGSwingLookback int     `yaml:"fvg_swing_lookback"`  // Lookback candles for swing point detection

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidationEnabled     bool    `yaml:"liquidity_invalidation_enabled"`
	LiquidityCloseBeyondEnabled      bool    `yaml:"liquidity_close_beyond_enabled"`
	LiquiditySwingRetracementEnabled bool    `yaml:"liquidity_swing_retracement_enabled"`
	LiquiditySwingRetracementPct     float64 `yaml:"liquidity_swing_retracement_pct"`

	// Candle/volume breakout confirmation used by watchlist for direct execution.
	CandleVolumeSignal CandleVolumeSignalConfig `yaml:"candle_volume_signal"`

	// Legacy orderflow config retained so deprecated packages still compile.
	Orderflow OrderflowConfig `yaml:"orderflow"`

	// Price Movement Validation
	// Skip publishing watchlist data if price has moved more than this % of the CHOCH range
	// after the break. Prevents stale entries where price already moved significantly.
	MaxPriceMovementPct float64 `yaml:"max_price_movement_pct"`

	ExecutionTimeframe  string                `yaml:"execution_timeframe"`
	SLBufferPercent     float64               `yaml:"sl_buffer_percent"`     // Buffer for SL calculation in pattern detection
	WatchlistTTLSeconds int                   `yaml:"watchlist_ttl_seconds"` // Watchlist entry expiry (choch_max_age_candles × choch_timeframe)
	APIRateLimiting     APIRateLimitingConfig `yaml:"api_rate_limiting"`
}

// CandleVolumeSignalConfig holds configuration for direct candle/volume signals.
type CandleVolumeSignalConfig struct {
	Enabled                bool    `yaml:"enabled"`
	VolumeAvgPeriod        int     `yaml:"volume_avg_period"`
	ATRPeriod              int     `yaml:"atr_period"`
	ATRMultiplierThreshold float64 `yaml:"atr_multiplier_threshold"`
	VolumeMultiplierMin    float64 `yaml:"volume_multiplier_min"`
}

// APIRateLimitingConfig holds API request throttling settings.
type APIRateLimitingConfig struct {
	Enabled           bool `yaml:"enabled"`
	RequestsPerSecond int  `yaml:"requests_per_second"`
	BurstCapacity     int  `yaml:"burst_capacity"`
}

// OrderflowConfig holds configuration for orderflow confirmation algorithms.
type OrderflowConfig struct {
	Enabled                bool    `yaml:"enabled"`
	ConfirmationMode       string  `yaml:"confirmation_mode"` // required, boost, filter, independent
	LookbackCandles        int     `yaml:"lookback_candles"`
	MinCombinedScore       float64 `yaml:"min_combined_score"`
	RequireMultipleSignals bool    `yaml:"require_multiple_signals"`

	// Data source: "websocket" (real-time, for scalping) or "rest" (polling, for intraday/swing)
	DataSource string `yaml:"data_source"` // "websocket" or "rest", default: "websocket"

	// Breakout continuation mode: enforce direction based on VP level
	// VAH -> LONG only (breakout above value area, continuation up)
	// VAL -> SHORT only (breakout below value area, continuation down)
	BreakoutContinuationMode bool `yaml:"breakout_continuation_mode"`

	// Binance API rate limiting (requests per second)
	// Binance allows 10 req/s, default is 7 for safety margin
	BinanceRateLimit float64 `yaml:"binance_rate_limit"`

	// WebSocket configuration (for scalping - real-time)
	WebSocket WebSocketOrderflowConfig `yaml:"websocket"`

	// REST API configuration (for intraday/swing - polling)
	REST RESTOrderflowConfig `yaml:"rest"`

	DeltaExhaustion         DeltaExhaustionConfig         `yaml:"delta_exhaustion"`
	Absorption              AbsorptionConfig              `yaml:"absorption"`
	ImbalanceFlip           ImbalanceFlipConfig           `yaml:"imbalance_flip"`
	VolumeSpikeNoProgress   VolumeSpikeNoProgressConfig   `yaml:"volume_spike_no_progress"`
	StackedImbalanceFailure StackedImbalanceFailureConfig `yaml:"stacked_imbalance_failure"`
	ZoneImbalance           ZoneImbalanceConfig           `yaml:"zone_imbalance"`
}

// RESTOrderflowConfig holds REST API-specific orderflow configuration.
type RESTOrderflowConfig struct {
	Enabled         bool   `yaml:"enabled"`
	PollInterval    int    `yaml:"poll_interval_seconds"` // How often to poll for data (default: 60)
	CandleTimeframe string `yaml:"candle_timeframe"`      // Candle timeframe to fetch (default: "5m")
	CandleLimit     int    `yaml:"candle_limit"`          // Number of candles to fetch (default: 50)
	SignalTTL       int    `yaml:"signal_ttl_seconds"`    // Signal TTL in Redis (default: 300)
	RateLimitPerSec int    `yaml:"rate_limit_per_sec"`    // Max requests per second (default: 5)
}

// WebSocketOrderflowConfig holds WebSocket-specific orderflow configuration.
type WebSocketOrderflowConfig struct {
	Enabled           bool   `yaml:"enabled"`
	Endpoint          string `yaml:"endpoint"`
	MaxSubscriptions  int    `yaml:"max_subscriptions"`
	SubscriptionTTL   int    `yaml:"subscription_ttl_seconds"`
	ReconnectDelay    int    `yaml:"reconnect_delay_seconds"`
	ReconnectMaxDelay int    `yaml:"reconnect_max_delay_seconds"`
	PingInterval      int    `yaml:"ping_interval_seconds"`
	CandleTimeframe   int    `yaml:"candle_timeframe_seconds"`
	SignalTTL         int    `yaml:"signal_ttl_seconds"`
	CandleTTL         int    `yaml:"candle_ttl_seconds"`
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

// WatcherConfig holds LTF confirmation and execution settings for the Watcher service.
type WatcherConfig struct {
	Enabled          bool `yaml:"enabled"`
	ExecutionEnabled bool `yaml:"execution_enabled"` // If false, skip order placement (dry run mode)

	// Worker pool configuration
	MaxWorkers int `yaml:"max_workers"`

	// LTF timeframe for CHOCH detection
	LTFTimeframe string `yaml:"ltf_timeframe"`
	LTFCandles   int    `yaml:"ltf_candles"` // Number of candles to fetch for CHOCH detection

	// CHOCH detection settings
	CHOCHSwingLookback          int     `yaml:"choch_swing_lookback"`           // Swing lookback for BOS validation
	CHOCHInternalRetracementPct float64 `yaml:"choch_internal_retracement_pct"` // Min retracement % for valid internal level (0.5 = 50%)
	CHOCHMaxAgeCandles          int     `yaml:"choch_max_age_candles"`          // Max age of CHOCH to be valid
	CHOCHPOIZoneFibLevel        float64 `yaml:"choch_poi_zone_fib_level"`       // POI Zone Fibonacci level (0.382 = 38.2%)

	// CVD Confirmation settings
	CVDConfirmationEnabled bool   `yaml:"cvd_confirmation_enabled"` // Enable CVD slope confirmation before trade
	CVDLookbackCandles     int    `yaml:"cvd_lookback_candles"`     // Number of candles for CVD slope (default: 5)
	CVDTimeframe           string `yaml:"cvd_timeframe"`            // Timeframe for CVD calculation (default: "15m")

	// Order Execution
	OrderType            string `yaml:"order_type"`
	TradeCooldownEnabled bool   `yaml:"trade_cooldown_enabled"`
	TradeCooldownMinutes int    `yaml:"trade_cooldown_minutes"`

	// Stop Loss & Take Profit
	SLPercent       float64 `yaml:"sl_percent"` // Stop loss distance as % of entry (e.g., 1.0 = 1%)
	TPPercent       float64 `yaml:"tp_percent"` // Take profit distance as % of entry (e.g., 3.0 = 3%)
	SLBufferPercent float64 `yaml:"sl_buffer_percent"`
	UseWatchlistTP  bool    `yaml:"use_watchlist_tp"`

	// Session-based trading filter
	// Only trade during defined sessions and only use VP from the current session
	SessionTradingEnabled bool `yaml:"session_trading_enabled"`
}

// MultiExchangeConfig holds configuration for multiple exchanges.
type MultiExchangeConfig struct {
	Exchanges []ExchangeInstanceConfig `yaml:"exchanges"`
}

// ExchangeInstanceConfig holds configuration for a single exchange instance.
type ExchangeInstanceConfig struct {
	Name       string   `yaml:"name"`        // Exchange identifier: "coindcx", "binance", "bybit", etc.
	Enabled    bool     `yaml:"enabled"`     // Whether this exchange is active
	BaseURL    string   `yaml:"base_url"`    // API base URL
	UseFutures bool     `yaml:"use_futures"` // Whether to use futures API
	Symbols    []string `yaml:"symbols"`     // Symbols to trade on this exchange (overrides global if set)
}

// LoggingConfig holds logging settings.
type LoggingConfig struct {
	Level       string `yaml:"level"`
	File        string `yaml:"file"`
	MaxBytes    int    `yaml:"max_bytes"`
	BackupCount int    `yaml:"backup_count"`
	// OpenTelemetry/Loki configuration
	LokiEnabled     bool   `yaml:"loki_enabled"`
	LokiEndpoint    string `yaml:"loki_endpoint"`    // OTLP endpoint (e.g., https://otlp-gateway-prod-ap-south-1.grafana.net/otlp)
	LokiAuthHeader  string `yaml:"loki_auth_header"` // Pre-encoded Authorization header (Basic xxx)
	LokiBatchSize   int    `yaml:"loki_batch_size"`
	LokiFlushPeriod int    `yaml:"loki_flush_period_seconds"`
}

// MarketConfig holds market-related settings.
type MarketConfig struct {
	Symbols []string `yaml:"symbols"`
}

// TelegramConfig holds Telegram MTProto configuration.
type TelegramConfig struct {
	Enabled      bool   // Enable/disable Telegram notifications
	APIID        int    // Telegram API ID from my.telegram.org
	APIHash      string // Telegram API Hash from my.telegram.org
	Phone        string // Phone number for authentication
	ChatID       int64  // Chat/Channel ID to send messages to
	SessionFile  string // Path to session file for persistent auth
	ChartBaseURL string // Base URL for chart screenshots (e.g., "http://localhost:3000")

	// Chart screenshot settings - number of candles to display
	HTFChartCandles       int // Candles for HTF/liquidation chart (default: 200)
	WatchlistChartCandles int // Candles for watchlist/POI chart (default: 200)
	LTFChartCandles       int // Candles for LTF/execution chart (default: 100)
}

// ExchangeCredentials holds API credentials for a specific exchange.
type ExchangeCredentials struct {
	Name      string // Exchange name (matches ExchangeInstanceConfig.Name)
	APIKey    string
	APISecret string
}

// MultiExchangeCredentials holds credentials for multiple exchanges.
type MultiExchangeCredentials struct {
	Credentials []ExchangeCredentials
}

// Load loads configuration from a YAML file.
// It checks for TRADING_PROFILE env var (scalping, intraday, swing) to load from profile-specific folders.
func Load(configPath string) (*Config, error) {
	// Load .env file first so environment variables are available for expansion
	for _, path := range []string{".env", "../.env", "../../.env"} {
		if _, err := os.Stat(path); err == nil {
			_ = godotenv.Load(path)
			break
		}
	}

	// Check for TRADING_PROFILE env var to determine config folder
	// Default to "swing" if not set
	profile := os.Getenv("TRADING_PROFILE")
	if profile == "" {
		profile = "swing"
	}
	p := filepath.Clean(configPath)

	// Validate and redirect to profile-specific folder
	validProfiles := map[string]bool{"scalping": true, "intraday": true, "swing": true}
	if !validProfiles[profile] {
		return nil, fmt.Errorf("invalid TRADING_PROFILE: %s (must be scalping, intraday, or swing)", profile)
	}

	// Replace configs/ with configs/{profile}/
	dir := filepath.Dir(p)
	base := filepath.Base(p)
	if strings.HasSuffix(dir, "configs") {
		p = filepath.Join(dir, profile, base)
	} else if strings.Contains(dir, "configs") {
		// Already in a profile folder, replace it
		parts := strings.Split(dir, string(filepath.Separator))
		for i, part := range parts {
			if part == "configs" && i+1 < len(parts) {
				parts[i+1] = profile
				break
			}
		}
		p = filepath.Join(append(parts, base)...)
	}

	// Support split config: if a sibling shared.yaml exists, merge it with the service config.
	//
	// Example:
	// - configs/shared.yaml
	// - configs/service_c.yaml
	//
	// service file overrides shared.
	var merged map[string]any
	sharedPath := filepath.Join(filepath.Dir(p), "shared.yaml")
	if filepath.Base(p) != "shared.yaml" {
		if _, err := os.Stat(sharedPath); err == nil {
			sharedBytes, err := os.ReadFile(sharedPath)
			if err != nil {
				return nil, fmt.Errorf("failed to read shared config file: %w", err)
			}
			serviceBytes, err := os.ReadFile(p)
			if err != nil {
				return nil, fmt.Errorf("failed to read config file: %w", err)
			}

			var shared map[string]any
			var svc map[string]any
			if err := yaml.Unmarshal(sharedBytes, &shared); err != nil {
				return nil, fmt.Errorf("failed to parse shared config file: %w", err)
			}
			if err := yaml.Unmarshal(serviceBytes, &svc); err != nil {
				return nil, fmt.Errorf("failed to parse config file: %w", err)
			}

			merged = deepMerge(shared, svc)
		}
	}

	if merged == nil {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
		if err := yaml.Unmarshal(data, &merged); err != nil {
			return nil, fmt.Errorf("failed to parse config file: %w", err)
		}
	}

	mergedBytes, err := yaml.Marshal(merged)
	if err != nil {
		return nil, fmt.Errorf("failed to re-marshal merged config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(mergedBytes, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse merged config: %w", err)
	}

	// Set defaults (only env var overrides)
	cfg.setDefaults()

	// Validate all required config values are present
	if err := cfg.validate(); err != nil {
		panic(fmt.Sprintf("Config validation failed: %v", err))
	}

	return &cfg, nil
}

func deepMerge(base map[string]any, override map[string]any) map[string]any {
	out := make(map[string]any, len(base))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range override {
		bv, ok := out[k]
		if ok {
			bm, bok := bv.(map[string]any)
			om, ook := v.(map[string]any)
			if bok && ook {
				out[k] = deepMerge(bm, om)
				continue
			}
		}
		out[k] = v
	}
	return out
}

// setDefaults only handles environment variable overrides - NO default values.
// All config values MUST be set in YAML files. Missing values will cause panic.
func (c *Config) setDefaults() {
	// Environment variable overrides for infrastructure (Redis)
	if envHost := os.Getenv("REDIS_HOST"); envHost != "" {
		c.Redis.Host = envHost
	}

	// Expand environment variables in Redis config
	c.Redis.Host = expandEnvVar(c.Redis.Host)
	c.Redis.PortStr = expandEnvVar(c.Redis.PortStr)

	// Convert port string to int
	if c.Redis.PortStr != "" {
		if port, err := strconv.Atoi(c.Redis.PortStr); err == nil {
			c.Redis.Port = port
		}
	}
	// Fallback to REDIS_PORT env var if not set
	if c.Redis.Port == 0 {
		if envPort := os.Getenv("REDIS_PORT"); envPort != "" {
			if port, err := strconv.Atoi(envPort); err == nil {
				c.Redis.Port = port
			}
		}
	}
	// Default to 6379 if still not set
	if c.Redis.Port == 0 {
		c.Redis.Port = 6379
	}

	if c.Redis.Username != nil {
		expanded := expandEnvVar(*c.Redis.Username)
		c.Redis.Username = &expanded
	}
	if c.Redis.Password != nil {
		expanded := expandEnvVar(*c.Redis.Password)
		c.Redis.Password = &expanded
	}

	// Expand environment variables in Loki/OTel config
	c.Logging.LokiEndpoint = expandEnvVar(c.Logging.LokiEndpoint)
	c.Logging.LokiAuthHeader = expandEnvVar(c.Logging.LokiAuthHeader)

	// Debug output for CHOCH config
	if c.Strategy.StrategyExecution.CHOCHMaxAgeCandles > 0 {
		fmt.Printf("DEBUG: CHOCHMaxAgeCandles loaded from config: %d\n", c.Strategy.StrategyExecution.CHOCHMaxAgeCandles)
	}

	// Max risk per trade override from environment
	if envRisk := os.Getenv("MAX_RISK_PER_TRADE_PCT"); envRisk != "" {
		if v, err := strconv.ParseFloat(envRisk, 64); err == nil {
			c.RiskManagement.MaxRiskPerTradePct = v
		}
	}

	// Position limits override from environment
	if envMaxPos := os.Getenv("MAX_OPEN_POSITIONS"); envMaxPos != "" {
		if v, err := strconv.Atoi(envMaxPos); err == nil {
			c.PositionLimits.MaxOpenPositions = v
		}
	}

	// Load Telegram configuration from environment
	c.loadTelegramConfig()
}

// loadTelegramConfig loads Telegram MTProto configuration from environment variables.
func (c *Config) loadTelegramConfig() {
	// API ID
	if apiID := os.Getenv("TELEGRAM_API_ID"); apiID != "" {
		if v, err := strconv.Atoi(apiID); err == nil {
			c.Telegram.APIID = v
		}
	}

	// API Hash
	c.Telegram.APIHash = os.Getenv("TELEGRAM_API_HASH")

	// Phone number
	c.Telegram.Phone = os.Getenv("TELEGRAM_PHONE")

	// Chat ID
	if chatID := os.Getenv("TELEGRAM_CHAT_ID"); chatID != "" {
		if v, err := strconv.ParseInt(chatID, 10, 64); err == nil {
			c.Telegram.ChatID = v
		}
	}

	// Session file path
	c.Telegram.SessionFile = os.Getenv("TELEGRAM_SESSION_FILE")
	if c.Telegram.SessionFile == "" {
		c.Telegram.SessionFile = DefaultTelegramSessionFile
	}

	// Chart base URL for screenshots
	c.Telegram.ChartBaseURL = os.Getenv("TELEGRAM_CHART_BASE_URL")
	if c.Telegram.ChartBaseURL == "" {
		c.Telegram.ChartBaseURL = DefaultTelegramChartBaseURL
	}

	// Chart candle counts
	if htfCandles := os.Getenv("TELEGRAM_HTF_CHART_CANDLES"); htfCandles != "" {
		if v, err := strconv.Atoi(htfCandles); err == nil {
			c.Telegram.HTFChartCandles = v
		}
	}
	if c.Telegram.HTFChartCandles == 0 {
		c.Telegram.HTFChartCandles = DefaultTelegramHTFChartCandles
	}

	if watchlistCandles := os.Getenv("TELEGRAM_WATCHLIST_CHART_CANDLES"); watchlistCandles != "" {
		if v, err := strconv.Atoi(watchlistCandles); err == nil {
			c.Telegram.WatchlistChartCandles = v
		}
	}
	if c.Telegram.WatchlistChartCandles == 0 {
		c.Telegram.WatchlistChartCandles = DefaultTelegramWatchlistCandles
	}

	if ltfCandles := os.Getenv("TELEGRAM_LTF_CHART_CANDLES"); ltfCandles != "" {
		if v, err := strconv.Atoi(ltfCandles); err == nil {
			c.Telegram.LTFChartCandles = v
		}
	}
	if c.Telegram.LTFChartCandles == 0 {
		c.Telegram.LTFChartCandles = DefaultTelegramLTFChartCandles
	}

	// Enable Telegram if all required fields are present
	c.Telegram.Enabled = c.Telegram.APIID != 0 &&
		c.Telegram.APIHash != "" &&
		c.Telegram.Phone != "" &&
		c.Telegram.ChatID != 0
}

// expandEnvVar expands ${VAR} or $VAR patterns in a string.
func expandEnvVar(s string) string {
	// Match ${VAR} pattern
	re := regexp.MustCompile(`\$\{([^}]+)\}`)
	result := re.ReplaceAllStringFunc(s, func(match string) string {
		varName := match[2 : len(match)-1] // Remove ${ and }
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match // Keep original if not found
	})

	// Also handle $VAR pattern (without braces)
	re2 := regexp.MustCompile(`\$([A-Z_][A-Z0-9_]*)`)
	result = re2.ReplaceAllStringFunc(result, func(match string) string {
		varName := match[1:] // Remove $
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match
	})

	return result
}

// validate checks that basic required config values are present.
// Service-specific validation happens at service initialization time.
func (c *Config) validate() error {
	var missing []string

	// Only validate truly shared infrastructure config
	if c.Redis.Host == "" {
		missing = append(missing, "redis.host")
	}
	if c.Redis.Port == 0 {
		missing = append(missing, "redis.port")
	}
	if c.Redis.KeyPrefix == "" {
		missing = append(missing, "redis.key_prefix")
	}
	if c.Logging.Level == "" {
		missing = append(missing, "logging.level")
	}

	if len(missing) > 0 {
		return fmt.Errorf("missing required config values: %v", missing)
	}
	return nil
}

// LoadMultiExchangeCredentials loads credentials for multiple exchanges from environment variables.
// Environment variable naming convention:
//   - {EXCHANGE}_API_KEY (e.g., COINDCX_API_KEY, BINANCE_API_KEY, BYBIT_API_KEY)
//   - {EXCHANGE}_API_SECRET (e.g., COINDCX_API_SECRET, BINANCE_API_SECRET, BYBIT_API_SECRET)
func LoadMultiExchangeCredentials(envPath string, exchangeNames []string) (*MultiExchangeCredentials, error) {
	// Try to load .env file if it exists
	if envPath != "" {
		_ = godotenv.Load(envPath)
	} else {
		// Try common locations
		for _, path := range []string{".env", "../.env", "../../.env"} {
			if _, err := os.Stat(path); err == nil {
				_ = godotenv.Load(path)
				break
			}
		}
	}

	creds := &MultiExchangeCredentials{
		Credentials: make([]ExchangeCredentials, 0, len(exchangeNames)),
	}

	for _, name := range exchangeNames {
		// Convert exchange name to uppercase for env var lookup
		envPrefix := strings.ToUpper(name)
		apiKey := os.Getenv(envPrefix + "_API_KEY")
		apiSecret := os.Getenv(envPrefix + "_API_SECRET")

		if apiKey == "" || apiSecret == "" {
			return nil, fmt.Errorf("%s_API_KEY and %s_API_SECRET must be set for exchange %s",
				envPrefix, envPrefix, name)
		}

		creds.Credentials = append(creds.Credentials, ExchangeCredentials{
			Name:      name,
			APIKey:    apiKey,
			APISecret: apiSecret,
		})
	}

	return creds, nil
}

// GetCredentialsForExchange returns credentials for a specific exchange.
func (m *MultiExchangeCredentials) GetCredentialsForExchange(name string) (*ExchangeCredentials, error) {
	for i := range m.Credentials {
		if strings.EqualFold(m.Credentials[i].Name, name) {
			return &m.Credentials[i], nil
		}
	}
	return nil, fmt.Errorf("credentials not found for exchange: %s", name)
}

// GetEnabledExchanges returns a list of enabled exchange configurations.
func (c *Config) GetEnabledExchanges() []ExchangeInstanceConfig {
	enabled := make([]ExchangeInstanceConfig, 0)
	for _, ex := range c.Exchanges.Exchanges {
		if ex.Enabled {
			enabled = append(enabled, ex)
		}
	}
	return enabled
}

// GetEnabledExchangeNames returns names of all enabled exchanges.
func (c *Config) GetEnabledExchangeNames() []string {
	names := make([]string, 0)
	for _, ex := range c.Exchanges.Exchanges {
		if ex.Enabled {
			names = append(names, ex.Name)
		}
	}
	return names
}

// FindConfigPath attempts to find the config file in common locations.
func FindConfigPath(basePath string) string {
	paths := []string{
		filepath.Join(basePath, "config.yaml"),
		filepath.Join(basePath, "..", "config.yaml"),
		filepath.Join(basePath, "..", "..", "config.yaml"),
		"config.yaml",
	}

	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}

	return "config.yaml"
}
