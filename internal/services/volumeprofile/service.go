// Package volumeprofile implements the Volume Profile Service.
// This service replaces the Direction and Liquidation services with
// Volume Profile-based analysis for identifying key trading levels.
package volumeprofile

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	vp "github.com/asifr/quant-trading/internal/core/volumeprofile"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/common"
)

// ServiceConfig holds configuration for Volume Profile service.
type ServiceConfig struct {
	Timeframe               string
	TTL                     int // Cache TTL in seconds
	AnalysisIntervalSeconds int
	MaxCandles              int // Candles to fetch for VP calculation
	MaxWorkers              int

	// Volume Profile specific config
	ValueAreaPct    float64 // Default 0.70 (70%)
	NumLevels       int     // Number of price levels
	HVNMinVolumePct float64 // Minimum volume % for HVN
	LVNMaxVolumePct float64 // Maximum volume % for LVN
	MinNodeLevels   int     // Minimum consecutive levels for a node
	SessionType     string  // "daily", "weekly", "custom"
	SessionHours    int     // For custom session type

	// Multiple timeframe configs
	Timeframes []TimeframeConfig

	// VP Type: "structure" or "session"
	VPType string // "structure" (Order Block based) or "session" (trading session based)

	// Session-based VP config
	SessionVPEnabled    bool                       // Enable session-based VP
	SessionDefinitions  []config.SessionDefinition // Session definitions (Asia, London, NY)
	SessionLookbackDays int                        // Days to look back for session VP
	SessionTimeframe    string                     // Timeframe for session VP candles
	SessionBuildMinutes int                        // Minutes from session start to build VP (0 = full session)

	// Structure-based VP config
	StructureVPEnabled             bool    // Enable structure-based VP detection
	StructureLookbackH             int     // Hours to look back for structures (default: 72)
	StructureTimeframe             string  // Timeframe for structure detection (default: "5m")
	StructureMinStrength           float64 // Minimum OB strength/displacement (default: 2.0)
	StructureConsolidationLookback int     // Candles to look back for consolidation start (default: 15)
	StructureMinCandles            int     // Minimum candles in structure to be valid (default: 5)
	StructureNumLevels             int     // Number of price levels for structure VP (default: 80)
	StructureMinImpulsive          int     // Minimum impulsive candles in move (default: 3)
	StructureMaxOpposite           int     // Max opposite candles in impulsive move (default: 1)
	StructurePOCPositionPct        float64 // POC must be in top/bottom X% of range (default: 0.30)
	StructurePOCShiftPct           float64 // POC shift threshold as % of range (default: 0.05 = 5%)
	StructureMinConsolidation      int     // Minimum candles before OB for valid setup (default: 20)
}

// TimeframeConfig holds configuration for a single VP timeframe.
type TimeframeConfig struct {
	Name        string // Display name (e.g., "1h", "4h", "daily")
	CandleTF    string // Candle timeframe to fetch
	Candles     int    // Number of candles
	SessionType string // Session type
}

// Service is the Volume Profile Service.
type Service struct {
	config            ServiceConfig
	exchangeName      string
	symbols           []string
	redis             *repository.RedisRepository
	api               interfaces.MarketDataProvider
	logger            *logger.Logger
	analysisCycleLock *common.AnalysisCycleLock
	vpConfig          vp.Config
	obConfig          core.OrderBlockConfig
}

// Compile-time interface verification
var _ interfaces.VolumeProfileService = (*Service)(nil)

// NewServiceForExchange creates a new Volume Profile Service for a specific exchange.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Setup Redis with exchange-specific key prefix
	keyPrefix := cfg.Redis.KeyPrefix
	if exchangeName != "" {
		keyPrefix = fmt.Sprintf("%s:%s", cfg.Redis.KeyPrefix, strings.ToLower(exchangeName))
	}

	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: keyPrefix,
		TLS:       cfg.Redis.TLS,
	}
	if cfg.Redis.Username != nil {
		redisCfg.Username = *cfg.Redis.Username
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}

	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	return NewServiceWithDeps(cfg, api, redis, symbols, exchangeName, log)
}

// NewServiceWithDeps creates a Volume Profile Service with injected dependencies.
func NewServiceWithDeps(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	redis *repository.RedisRepository,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Parse service config from global config
	// Use VolumeProfile config if available, otherwise use defaults
	svcCfg := ServiceConfig{
		Timeframe:               cfg.Redis.AnalysisTimeframe,
		TTL:                     cfg.Redis.DirectionTTL, // Reuse direction TTL
		AnalysisIntervalSeconds: cfg.Redis.AnalysisIntervalSeconds,
		MaxCandles:              cfg.Redis.MaxCandles,
		MaxWorkers:              cfg.Redis.MaxWorkers,
		// VP defaults
		ValueAreaPct:    0.70,
		NumLevels:       100,
		HVNMinVolumePct: 0.02,
		LVNMaxVolumePct: 0.005,
		MinNodeLevels:   3,
		SessionType:     "daily",
		SessionHours:    24,
	}

	// Override with VP-specific config if available
	if cfg.VolumeProfile != nil {
		if cfg.VolumeProfile.Timeframe != "" {
			svcCfg.Timeframe = cfg.VolumeProfile.Timeframe
		}
		if cfg.VolumeProfile.TTL > 0 {
			svcCfg.TTL = cfg.VolumeProfile.TTL
		}
		if cfg.VolumeProfile.MaxCandles > 0 {
			svcCfg.MaxCandles = cfg.VolumeProfile.MaxCandles
		}
		if cfg.VolumeProfile.ValueAreaPct > 0 {
			svcCfg.ValueAreaPct = cfg.VolumeProfile.ValueAreaPct
		}
		if cfg.VolumeProfile.NumLevels > 0 {
			svcCfg.NumLevels = cfg.VolumeProfile.NumLevels
		}
		if cfg.VolumeProfile.SessionType != "" {
			svcCfg.SessionType = cfg.VolumeProfile.SessionType
		}

		// Parse multiple timeframes if configured
		if len(cfg.VolumeProfile.Timeframes) > 0 {
			for _, tf := range cfg.VolumeProfile.Timeframes {
				svcCfg.Timeframes = append(svcCfg.Timeframes, TimeframeConfig{
					Name:        tf.Name,
					CandleTF:    tf.CandleTF,
					Candles:     tf.Candles,
					SessionType: tf.SessionType,
				})
			}
		}
	}

	// If no timeframes configured, use legacy single timeframe
	if len(svcCfg.Timeframes) == 0 {
		svcCfg.Timeframes = []TimeframeConfig{
			{
				Name:        svcCfg.SessionType,
				CandleTF:    svcCfg.Timeframe,
				Candles:     svcCfg.MaxCandles,
				SessionType: svcCfg.SessionType,
			},
		}
	}

	// Default max candles if not configured
	if svcCfg.MaxCandles <= 0 {
		svcCfg.MaxCandles = 288 // 24 hours of 5-minute candles
	}

	// Structure-based VP defaults
	svcCfg.StructureVPEnabled = true           // Enable by default
	svcCfg.StructureLookbackH = 72             // 72 hours lookback
	svcCfg.StructureTimeframe = "5m"           // 5-minute candles for structure detection
	svcCfg.StructureMinStrength = 2.0          // Displacement must be 2× OB body (stricter)
	svcCfg.StructureConsolidationLookback = 15 // Look back 15 candles for consolidation
	svcCfg.StructureMinCandles = 5             // Minimum 5 candles in structure
	svcCfg.StructureNumLevels = 80             // 80 price levels for structure VP
	svcCfg.StructureMinImpulsive = 3           // Minimum 3 impulsive candles (stricter)
	svcCfg.StructureMaxOpposite = 1            // Max 1 opposite candle in move (stricter)
	svcCfg.StructurePOCPositionPct = 0.30      // POC must be in top/bottom 30% of range
	svcCfg.StructurePOCShiftPct = 0.05         // POC shift threshold 5% of range
	svcCfg.StructureMinConsolidation = 20      // Minimum 20 candles before OB

	// Override with config if available
	if cfg.VolumeProfile != nil {
		if cfg.VolumeProfile.StructureVPEnabled != nil {
			svcCfg.StructureVPEnabled = *cfg.VolumeProfile.StructureVPEnabled
		}
		if cfg.VolumeProfile.StructureLookbackH > 0 {
			svcCfg.StructureLookbackH = cfg.VolumeProfile.StructureLookbackH
		}
		if cfg.VolumeProfile.StructureTimeframe != "" {
			svcCfg.StructureTimeframe = cfg.VolumeProfile.StructureTimeframe
		}
		if cfg.VolumeProfile.StructureMinStrength > 0 {
			svcCfg.StructureMinStrength = cfg.VolumeProfile.StructureMinStrength
		}
		if cfg.VolumeProfile.StructureConsolidationLookback > 0 {
			svcCfg.StructureConsolidationLookback = cfg.VolumeProfile.StructureConsolidationLookback
		}
		if cfg.VolumeProfile.StructureMinCandles > 0 {
			svcCfg.StructureMinCandles = cfg.VolumeProfile.StructureMinCandles
		}
		if cfg.VolumeProfile.StructureNumLevels > 0 {
			svcCfg.StructureNumLevels = cfg.VolumeProfile.StructureNumLevels
		}
		if cfg.VolumeProfile.StructureMinImpulsive > 0 {
			svcCfg.StructureMinImpulsive = cfg.VolumeProfile.StructureMinImpulsive
		}
		if cfg.VolumeProfile.StructureMaxOpposite > 0 {
			svcCfg.StructureMaxOpposite = cfg.VolumeProfile.StructureMaxOpposite
		}
		if cfg.VolumeProfile.StructurePOCPositionPct > 0 {
			svcCfg.StructurePOCPositionPct = cfg.VolumeProfile.StructurePOCPositionPct
		}
		if cfg.VolumeProfile.StructurePOCShiftPct > 0 {
			svcCfg.StructurePOCShiftPct = cfg.VolumeProfile.StructurePOCShiftPct
		}
		if cfg.VolumeProfile.StructureMinConsolidation > 0 {
			svcCfg.StructureMinConsolidation = cfg.VolumeProfile.StructureMinConsolidation
		}

		// VP Type config
		if cfg.VolumeProfile.VPType != "" {
			svcCfg.VPType = cfg.VolumeProfile.VPType
		}

		// Session-based VP config
		if cfg.VolumeProfile.SessionVPEnabled != nil {
			svcCfg.SessionVPEnabled = *cfg.VolumeProfile.SessionVPEnabled
		}
		if len(cfg.VolumeProfile.SessionDefinitions) > 0 {
			svcCfg.SessionDefinitions = cfg.VolumeProfile.SessionDefinitions
		}
		if cfg.VolumeProfile.SessionLookbackDays > 0 {
			svcCfg.SessionLookbackDays = cfg.VolumeProfile.SessionLookbackDays
		}
		if cfg.VolumeProfile.SessionTimeframe != "" {
			svcCfg.SessionTimeframe = cfg.VolumeProfile.SessionTimeframe
		}
		// Parse session build minutes: "full" = 0, number = that many minutes
		if cfg.VolumeProfile.SessionBuildMinutes != "" && cfg.VolumeProfile.SessionBuildMinutes != "full" {
			if mins, err := strconv.Atoi(cfg.VolumeProfile.SessionBuildMinutes); err == nil && mins > 0 {
				svcCfg.SessionBuildMinutes = mins
			}
		}
	}

	// Set VP type defaults based on config
	if svcCfg.VPType == "" {
		svcCfg.VPType = "structure" // Default to structure-based VP
	}

	// Session VP defaults
	if svcCfg.VPType == "session" {
		svcCfg.SessionVPEnabled = true
		if svcCfg.SessionLookbackDays <= 0 {
			svcCfg.SessionLookbackDays = 5 // Default 5 days lookback
		}
		if svcCfg.SessionTimeframe == "" {
			svcCfg.SessionTimeframe = "5m" // Default 5-minute candles
		}
		// Default session definitions if not provided
		if len(svcCfg.SessionDefinitions) == 0 {
			svcCfg.SessionDefinitions = []config.SessionDefinition{
				{Name: "Asia", StartHour: 0, EndHour: 6, Enabled: true},
				{Name: "London", StartHour: 6, EndHour: 9, Enabled: true},
				{Name: "NY", StartHour: 12, EndHour: 15, Enabled: true},
			}
		}
	}

	// Use provided symbols or fall back to config
	if len(symbols) == 0 {
		symbols = cfg.Market.Symbols
	}

	// Add exchange name to logger context
	serviceLog := log
	if exchangeName != "" {
		serviceLog = log.WithField("exchange", exchangeName)
	}

	// Create distributed lock for analysis cycle coordination
	analysisCycleLock := common.NewAnalysisCycleLock(redis, "volumeprofile", 2*time.Minute, serviceLog)

	// Create VP calculation config
	vpConfig := vp.Config{
		ValueAreaPct:    svcCfg.ValueAreaPct,
		NumLevels:       svcCfg.NumLevels,
		HVNMinVolumePct: svcCfg.HVNMinVolumePct,
		LVNMaxVolumePct: svcCfg.LVNMaxVolumePct,
		MinNodeLevels:   svcCfg.MinNodeLevels,
		SessionType:     svcCfg.SessionType,
		SessionHours:    svcCfg.SessionHours,
	}

	// Create Order Block detection config (use configurable values)
	obConfig := core.OrderBlockConfig{
		MinImpulsive:      svcCfg.StructureMinImpulsive, // Minimum impulsive candles (default: 3)
		MaxLookback:       200,
		DisplacementMult:  svcCfg.StructureMinStrength, // Displacement multiplier (default: 2.0)
		MaxOppositeInMove: svcCfg.StructureMaxOpposite, // Max opposite candles (default: 1)
		ATRPeriod:         14,
		ATRMultiplier:     0.786,
		SwingLookback:     5,
	}

	return &Service{
		config:            svcCfg,
		exchangeName:      exchangeName,
		symbols:           symbols,
		redis:             redis,
		api:               api,
		logger:            serviceLog,
		analysisCycleLock: analysisCycleLock,
		vpConfig:          vpConfig,
		obConfig:          obConfig,
	}, nil
}

// Run runs the Volume Profile service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}
	if intervalSeconds == 0 {
		intervalSeconds = 60 // Default 1 minute
	}

	s.logger.Info().
		Int("interval_seconds", intervalSeconds).
		Int("symbols", len(s.symbols)).
		Int("lookback_hours", s.config.StructureLookbackH).
		Str("structure_timeframe", s.config.StructureTimeframe).
		Float64("min_strength", s.config.StructureMinStrength).
		Msg("🚀 Structure-based Volume Profile Service starting")

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	// Run immediately on start
	s.runAnalysisCycle(ctx)

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("Volume Profile Service shutting down")
			return ctx.Err()
		case <-ticker.C:
			s.runAnalysisCycle(ctx)
		}
	}
}

// runAnalysisCycle runs a single analysis cycle for all symbols.
// Supports both structure-based VP (consolidation → impulsive move) and session-based VP.
func (s *Service) runAnalysisCycle(ctx context.Context) {
	// Try to acquire distributed lock
	acquired, err := s.analysisCycleLock.TryAcquire(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to acquire analysis cycle lock")
		return
	}
	if !acquired {
		s.logger.Debug().Msg("Another instance is running analysis cycle, skipping")
		return
	}
	defer s.analysisCycleLock.Release(ctx)

	startTime := time.Now()

	s.logger.Info().
		Str("vp_type", s.config.VPType).
		Bool("session_vp_enabled", s.config.SessionVPEnabled).
		Int("session_definitions", len(s.config.SessionDefinitions)).
		Msg("🔄 Starting VP analysis cycle")

	// Run analysis based on VP type
	switch s.config.VPType {
	case "session":
		s.runSessionVPAnalysis(ctx, startTime)
	default: // "structure" or empty
		s.runStructureVPAnalysis(ctx, startTime)
	}
}

// runStructureVPAnalysis runs structure-based VP analysis (consolidation → impulsive move).
func (s *Service) runStructureVPAnalysis(ctx context.Context, startTime time.Time) {
	s.logger.Info().
		Int("symbols", len(s.symbols)).
		Int("lookback_hours", s.config.StructureLookbackH).
		Str("timeframe", s.config.StructureTimeframe).
		Msg("📊 Starting Structure-based Volume Profile analysis")

	// Run structure-based VP analysis
	structureResults := s.analyzeAllSymbolsStructureVP(ctx)

	structureCount := 0
	if len(structureResults) > 0 {
		// Clear old structure VP data
		if _, err := s.redis.DeleteByPattern(ctx, s.redis.BuildKey("structurevp", "*")); err != nil {
			s.logger.Error().Err(err).Msg("Failed to clear old structure VP data")
		}

		// Write new structure VP data
		if err := s.bulkWriteStructureVP(ctx, structureResults); err != nil {
			s.logger.Error().Err(err).Msg("Failed to write structure VP results")
		}
		structureCount = len(structureResults)
	}

	elapsed := time.Since(startTime)
	s.logger.Info().
		Int("symbols_with_structures", structureCount).
		Dur("elapsed", elapsed).
		Msg("✅ Structure VP analysis cycle complete")
}

// runSessionVPAnalysis runs session-based VP analysis (Asia, London, NY sessions).
func (s *Service) runSessionVPAnalysis(ctx context.Context, startTime time.Time) {
	s.logger.Info().
		Int("symbols", len(s.symbols)).
		Int("lookback_days", s.config.SessionLookbackDays).
		Str("timeframe", s.config.SessionTimeframe).
		Int("sessions", len(s.config.SessionDefinitions)).
		Msg("📊 Starting Session-based Volume Profile analysis")

	// Run session-based VP analysis
	sessionResults := s.analyzeAllSymbolsSessionVP(ctx)

	sessionCount := 0
	if len(sessionResults) > 0 {
		// Clear old structure VP data (session VP uses same key for frontend compatibility)
		if _, err := s.redis.DeleteByPattern(ctx, s.redis.BuildKey("structurevp", "*")); err != nil {
			s.logger.Error().Err(err).Msg("Failed to clear old structure VP data")
		}

		// Write new session VP data to structurevp key for frontend compatibility
		if err := s.bulkWriteStructureVP(ctx, sessionResults); err != nil {
			s.logger.Error().Err(err).Msg("Failed to write session VP results")
		}
		sessionCount = len(sessionResults)
	}

	elapsed := time.Since(startTime)
	s.logger.Info().
		Int("symbols_with_sessions", sessionCount).
		Dur("elapsed", elapsed).
		Msg("✅ Session VP analysis cycle complete")
}

// =============================================================================
// STRUCTURE-BASED VOLUME PROFILE (Consolidation → Impulsive Move)
// =============================================================================

// convertPriceLevels converts VP price levels to cache format.
func convertPriceLevels(levels []vp.PriceLevel, poc, vah, val float64) []models.PriceLevelCacheData {
	if len(levels) == 0 {
		return nil
	}

	// Find max volume for normalization
	maxVol := 0.0
	for _, level := range levels {
		if level.Volume > maxVol {
			maxVol = level.Volume
		}
	}

	// Convert levels, keeping all for proper histogram rendering
	result := make([]models.PriceLevelCacheData, len(levels))
	for i, level := range levels {
		// Normalize volume percentage relative to max (for bar width)
		volPct := 0.0
		if maxVol > 0 {
			volPct = (level.Volume / maxVol) * 100
		}

		result[i] = models.PriceLevelCacheData{
			Price:     level.Price,
			Volume:    level.Volume,
			VolumePct: volPct,
			IsPOC:     level.Price == poc,
			InVA:      level.Price >= val && level.Price <= vah,
		}
	}
	return result
}

// analyzeAllSymbolsStructureVP analyzes all symbols for structure-based VP patterns.
func (s *Service) analyzeAllSymbolsStructureVP(ctx context.Context) map[string]*models.StructureVPCollection {
	results := make(map[string]*models.StructureVPCollection)
	var mu sync.Mutex
	var wg sync.WaitGroup

	maxWorkers := s.config.MaxWorkers
	if maxWorkers <= 0 {
		maxWorkers = 50
	}

	s.logger.Info().
		Int("max_workers", maxWorkers).
		Int("symbols", len(s.symbols)).
		Msg("🚀 Starting parallel structure VP analysis")

	semaphore := make(chan struct{}, maxWorkers)

	for _, symbol := range s.symbols {
		wg.Add(1)
		go func(sym string) {
			defer wg.Done()

			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			result := s.analyzeSymbolStructureVP(ctx, sym)
			if result != nil && len(result.Structures) > 0 {
				mu.Lock()
				results[sym] = result
				mu.Unlock()
			}
		}(symbol)
	}

	wg.Wait()
	return results
}

// analyzeSymbolStructureVP analyzes a single symbol for structure-based VP patterns.
func (s *Service) analyzeSymbolStructureVP(ctx context.Context, symbol string) *models.StructureVPCollection {
	log := s.logger.WithSymbol(symbol)

	// Calculate candles needed for lookback period
	// For 5m candles: 72 hours = 72 * 12 = 864 candles
	candlesPerHour := 12 // 5-minute candles default

	switch s.config.StructureTimeframe {
	case "1m":
		candlesPerHour = 60
	case "15m":
		candlesPerHour = 4
	case "30m":
		candlesPerHour = 2
	case "1h":
		candlesPerHour = 1
	}
	candlesNeeded := s.config.StructureLookbackH * candlesPerHour

	// Fetch candles
	fetchStart := time.Now()
	candles, err := s.api.GetKlines(ctx, symbol, s.config.StructureTimeframe, candlesNeeded, true)
	fetchDuration := time.Since(fetchStart)

	if err != nil {
		log.Debug().Err(err).Msg("Failed to fetch candles for structure VP")
		return nil
	}

	if len(candles) < 50 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles for structure VP")
		return nil
	}

	// Detect Order Blocks (consolidation → impulsive move patterns)
	obStart := time.Now()
	obDetector := core.NewOrderBlockDetector(s.obConfig, s.logger.Logger)
	orderBlocks := obDetector.DetectAllOrderBlocks(candles)
	obDuration := time.Since(obStart)

	if len(orderBlocks) == 0 {
		log.Debug().Msg("No Order Blocks found for structure VP")
		return nil
	}

	// Log timing if slow
	if fetchDuration > 500*time.Millisecond || obDuration > 100*time.Millisecond {
		log.Debug().
			Dur("fetch_ms", fetchDuration).
			Dur("ob_detect_ms", obDuration).
			Int("candles", len(candles)).
			Int("order_blocks", len(orderBlocks)).
			Msg("⏱️ Symbol analysis timing")
	}

	log.Debug().Int("order_blocks", len(orderBlocks)).Msg("Order Blocks detected")

	// Get current price
	currentPrice := candles[len(candles)-1].Close

	// Convert Order Blocks to Structure VPs
	var structures []models.StructureVPCacheData
	for _, ob := range orderBlocks {
		structureVP := s.createStructureVPFromOB(candles, ob, symbol, currentPrice)
		if structureVP != nil {
			structures = append(structures, *structureVP)
		}
	}

	if len(structures) == 0 {
		return nil
	}

	// Sort structures by ImpulsiveEndIdx (oldest first, newest last)
	// This ensures the last element is always the most recent structure
	sort.Slice(structures, func(i, j int) bool {
		return structures[i].ImpulsiveEndIdx < structures[j].ImpulsiveEndIdx
	})

	// Count stats
	bullishCount := 0
	bearishCount := 0
	activeCount := 0
	for _, svp := range structures {
		if svp.Direction == models.DirectionBullish {
			bullishCount++
		} else {
			bearishCount++
		}
		if !svp.IsMitigated {
			activeCount++
		}
	}

	return &models.StructureVPCollection{
		Symbol:       symbol,
		Timestamp:    time.Now().Format(time.RFC3339),
		Timeframe:    s.config.StructureTimeframe,
		LookbackH:    s.config.StructureLookbackH,
		Structures:   structures,
		BullishCount: bullishCount,
		BearishCount: bearishCount,
		ActiveCount:  activeCount,
	}
}

// createStructureVPFromOB creates a StructureVPCacheData from an Order Block.
// VP is calculated from the start of consolidation to the end of the impulsive move.
func (s *Service) createStructureVPFromOB(candles models.CandleSlice, ob core.OrderBlockResult, symbol string, currentPrice float64) *models.StructureVPCacheData {
	// The OB candle is the last opposite candle before the impulsive move
	// We need to find the TRUE start of consolidation (where price started ranging)
	// and include the full impulsive move

	// Find consolidation start by detecting where the ranging/sideways movement began
	consolidationStartIdx := s.findConsolidationStart(candles, ob.CandleIdx)

	// The range ends at the last candle of the impulsive move
	rangeEndIdx := ob.ImpulsiveEndIdx
	if rangeEndIdx >= len(candles) {
		rangeEndIdx = len(candles) - 1
	}

	// Validate indices
	if consolidationStartIdx >= rangeEndIdx || consolidationStartIdx < 0 {
		return nil
	}

	// Extract ALL candles from consolidation start to impulsive move end
	// This is the full structure: consolidation + OB + impulsive move
	structureCandles := candles[consolidationStartIdx : rangeEndIdx+1]
	if len(structureCandles) < s.config.StructureMinCandles {
		return nil
	}

	// Calculate VP for the ENTIRE structure (consolidation + impulsive move)
	vpConfig := vp.Config{
		ValueAreaPct:    s.config.ValueAreaPct,
		NumLevels:       s.config.StructureNumLevels,
		HVNMinVolumePct: s.config.HVNMinVolumePct,
		LVNMaxVolumePct: s.config.LVNMaxVolumePct,
		MinNodeLevels:   s.config.MinNodeLevels,
		SessionType:     "custom",
	}

	profile := vp.Calculate(structureCandles, vpConfig)
	if profile == nil {
		return nil
	}

	// POC Position Filter:
	// For bearish OB: POC should be in the UPPER part of the range (sellers accumulated high)
	// For bullish OB: POC should be in the LOWER part of the range (buyers accumulated low)
	// Use the FULL price range of the structure, not just the value area
	if s.config.StructurePOCPositionPct > 0 {
		// Calculate full price range of the structure
		structureHigh := structureCandles[0].High
		structureLow := structureCandles[0].Low
		for _, c := range structureCandles {
			if c.High > structureHigh {
				structureHigh = c.High
			}
			if c.Low < structureLow {
				structureLow = c.Low
			}
		}
		fullRange := structureHigh - structureLow

		if fullRange > 0 {
			// Calculate POC position as percentage from bottom (0 = at low, 1 = at high)
			pocPositionFromBottom := (profile.POC - structureLow) / fullRange

			if ob.Direction == models.DirectionBearish {
				// For bearish: POC must be in upper X% (e.g., above 60% if threshold is 40%)
				if pocPositionFromBottom < (1 - s.config.StructurePOCPositionPct) {
					return nil // POC too low for bearish OB
				}
			} else {
				// For bullish: POC must be in lower X% (e.g., below 40% if threshold is 40%)
				if pocPositionFromBottom > s.config.StructurePOCPositionPct {
					return nil // POC too high for bullish OB
				}
			}
		}
	}

	// Generate unique structure ID
	structureID := generateStructureID(symbol, ob.Candle.Timestamp, ob.Direction)

	// Calculate displacement percentage
	displacementPct := 0.0
	if ob.CandleIdx < len(candles) && ob.ImpulsiveEndIdx < len(candles) {
		obPrice := ob.Candle.Close
		endPrice := candles[ob.ImpulsiveEndIdx].Close
		if obPrice > 0 {
			displacementPct = ((endPrice - obPrice) / obPrice) * 100
			if displacementPct < 0 {
				displacementPct = -displacementPct
			}
		}
	}

	// Check if price is in zone
	isInZone := currentPrice >= ob.Low && currentPrice <= ob.High

	// Check if zone has been mitigated (price returned to zone after impulsive move)
	isMitigated := false
	for i := ob.ImpulsiveEndIdx + 1; i < len(candles); i++ {
		if candles[i].Low <= ob.High && candles[i].High >= ob.Low {
			isMitigated = true
			break
		}
	}

	// Calculate distance to zone
	distanceToZone := 0.0
	if currentPrice > ob.High {
		distanceToZone = ((currentPrice - ob.High) / ob.High) * 100
	} else if currentPrice < ob.Low {
		distanceToZone = ((ob.Low - currentPrice) / ob.Low) * 100
	}

	// Convert price levels
	priceLevels := convertPriceLevels(profile.PriceLevels, profile.POC, profile.VAH, profile.VAL)

	return &models.StructureVPCacheData{
		Symbol:    symbol,
		Timestamp: time.Now().Format(time.RFC3339),

		StructureID:   structureID,
		StructureType: "orderblock",
		Direction:     ob.Direction,

		StartTime: candles[consolidationStartIdx].Timestamp.Format(time.RFC3339),
		EndTime:   candles[rangeEndIdx].Timestamp.Format(time.RFC3339),

		ConsolidationStartIdx: consolidationStartIdx,
		ConsolidationEndIdx:   ob.CandleIdx, // OB candle is end of consolidation
		ImpulsiveStartIdx:     ob.ImpulsiveStartIdx,
		ImpulsiveEndIdx:       rangeEndIdx,

		POC: profile.POC,
		VAH: profile.VAH,
		VAL: profile.VAL,

		ZoneHigh: ob.High,
		ZoneLow:  ob.Low,

		PriceLevels: priceLevels,

		TotalVolume:     profile.TotalVolume,
		ValueAreaPct:    profile.ValueAreaPct,
		CandlesInRange:  len(structureCandles), // Full structure range
		ImpulsiveCount:  ob.ImpulsiveCount,
		DisplacementPct: displacementPct,

		Strength: ob.Strength,

		CurrentPrice:   currentPrice,
		DistanceToZone: distanceToZone,
		IsInZone:       isInZone,
		IsMitigated:    isMitigated,
	}
}

// findConsolidationStart finds where the consolidation/ranging period began before the OB.
//
// Algorithm:
// 1. Find the OB (already done)
// 2. Start with N=20 candles before OB, calculate VP and get POC
// 3. Keep moving backward (adding candles), recalculating VP each time
// 4. When POC shifts significantly, we've found the consolidation boundary
// 5. The consolidation is from that candle to the last impulsive candle
// Returns -1 if consolidation is invalid (not enough candles before OB)
func (s *Service) findConsolidationStart(candles models.CandleSlice, obIdx int) int {
	if obIdx <= 0 || obIdx >= len(candles) {
		return -1
	}

	// Initial lookback for first VP calculation
	initialLookback := s.config.StructureConsolidationLookback
	if initialLookback <= 0 {
		initialLookback = 10
	}
	startIdx := obIdx - initialLookback
	if startIdx < 0 {
		startIdx = 0
	}

	// Need at least 5 candles
	if obIdx-startIdx < 5 {
		return -1
	}

	// Calculate initial VP and POC from the initial window (OB back to startIdx)
	initialCandles := candles[startIdx : obIdx+1]
	initialPOC := s.calculatePOC(initialCandles)
	if initialPOC == 0 {
		return -1
	}

	// POC shift threshold: if POC moves more than this %, it's a significant shift
	// Use percentage of the initial range
	initialHigh := initialCandles[0].High
	initialLow := initialCandles[0].Low
	for _, c := range initialCandles {
		if c.High > initialHigh {
			initialHigh = c.High
		}
		if c.Low < initialLow {
			initialLow = c.Low
		}
	}
	initialRange := initialHigh - initialLow
	if initialRange == 0 {
		return -1
	}

	// POC shift threshold from config (default 5%)
	pocShiftPct := s.config.StructurePOCShiftPct
	if pocShiftPct <= 0 {
		pocShiftPct = 0.05 // Default 5%
	}
	pocShiftThreshold := initialRange * pocShiftPct

	// Max lookback: allow walking back up to 5x the initial lookback
	maxLookback := initialLookback * 5
	earliestIdx := obIdx - maxLookback
	if earliestIdx < 0 {
		earliestIdx = 0
	}

	consolidationStart := startIdx
	previousPOC := initialPOC

	// Walk backwards, adding one candle at a time and recalculating POC
	for i := startIdx - 1; i >= earliestIdx; i-- {
		// Calculate VP with candles from i to obIdx
		expandedCandles := candles[i : obIdx+1]
		newPOC := s.calculatePOC(expandedCandles)

		if newPOC == 0 {
			consolidationStart = i + 1
			break
		}

		// Check if POC has shifted significantly
		pocShift := newPOC - previousPOC
		if pocShift < 0 {
			pocShift = -pocShift
		}

		if pocShift > pocShiftThreshold {
			// POC shifted - consolidation starts at the next candle (not this one)
			consolidationStart = i + 1
			break
		}

		// POC stable - this candle is part of consolidation
		consolidationStart = i
		previousPOC = newPOC
	}

	// Check minimum consolidation candles requirement
	minConsolidation := s.config.StructureMinConsolidation
	if minConsolidation <= 0 {
		minConsolidation = 20 // Default 20 candles
	}
	consolidationCandles := obIdx - consolidationStart
	if consolidationCandles < minConsolidation {
		return -1 // Invalid setup - not enough consolidation candles
	}

	return consolidationStart
}

// calculatePOC calculates the Point of Control (price with highest volume) for given candles.
func (s *Service) calculatePOC(candles models.CandleSlice) float64 {
	if len(candles) < 3 {
		return 0
	}

	vpConfig := vp.Config{
		ValueAreaPct:    0.70,
		NumLevels:       50,
		HVNMinVolumePct: 0.02,
		LVNMaxVolumePct: 0.005,
		MinNodeLevels:   2,
		SessionType:     "custom",
	}

	profile := vp.Calculate(candles, vpConfig)
	if profile == nil {
		return 0
	}

	return profile.POC
}

// bulkWriteStructureVP writes all structure VP results to Redis.
func (s *Service) bulkWriteStructureVP(ctx context.Context, results map[string]*models.StructureVPCollection) error {
	s.logger.Debug().
		Int("symbols", len(results)).
		Msg("📝 Writing session VP data to Redis")

	writeCount := 0
	for symbol, data := range results {
		jsonData, err := json.Marshal(data)
		if err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal structure VP data")
			continue
		}

		key := s.redis.BuildKey("structurevp", symbol)
		ttl := time.Duration(s.config.TTL) * time.Second
		if err := s.redis.Set(ctx, key, string(jsonData), ttl); err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to write structure VP to Redis")
		} else {
			writeCount++
		}
	}

	s.logger.Debug().
		Int("written", writeCount).
		Int("total", len(results)).
		Msg("✅ Redis write complete")

	return nil
}

// GetStructureVP retrieves structure-based VP data for a symbol from Redis.
func (s *Service) GetStructureVP(ctx context.Context, symbol string) (*models.StructureVPCollection, error) {
	key := s.redis.BuildKey("structurevp", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}

	var svpData models.StructureVPCollection
	if err := json.Unmarshal([]byte(data), &svpData); err != nil {
		return nil, fmt.Errorf("failed to unmarshal structure VP data: %w", err)
	}

	return &svpData, nil
}

// generateStructureID creates a unique ID for a structure pattern.
func generateStructureID(symbol string, timestamp time.Time, direction string) string {
	input := fmt.Sprintf("%s:%s:%s", symbol, timestamp.Format(time.RFC3339), direction)
	hash := md5.Sum([]byte(input))
	return fmt.Sprintf("%x", hash[:8])
}

// =============================================================================
// SESSION-BASED VOLUME PROFILE (Asia, London, NY Sessions)
// =============================================================================

// analyzeAllSymbolsSessionVP analyzes all symbols for session-based VP.
func (s *Service) analyzeAllSymbolsSessionVP(ctx context.Context) map[string]*models.StructureVPCollection {
	results := make(map[string]*models.StructureVPCollection)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var processedCount int32
	var successCount int32

	maxWorkers := s.config.MaxWorkers
	if maxWorkers <= 0 {
		maxWorkers = 50
	}

	s.logger.Info().
		Int("max_workers", maxWorkers).
		Int("symbols", len(s.symbols)).
		Msg("🚀 Starting parallel session VP analysis")

	semaphore := make(chan struct{}, maxWorkers)
	totalSymbols := len(s.symbols)

	for _, symbol := range s.symbols {
		wg.Add(1)
		go func(sym string) {
			defer wg.Done()

			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			sessionVPs := s.analyzeSymbolSessionVP(ctx, sym)

			// Atomic increment
			processed := int(atomic.AddInt32(&processedCount, 1))

			if sessionVPs != nil && len(sessionVPs.Structures) > 0 {
				mu.Lock()
				results[sym] = sessionVPs
				mu.Unlock()
				atomic.AddInt32(&successCount, 1)

				// Log every symbol with its session count
				s.logger.Debug().
					Str("symbol", sym).
					Int("sessions", len(sessionVPs.Structures)).
					Int("bullish", sessionVPs.BullishCount).
					Int("bearish", sessionVPs.BearishCount).
					Msgf("📊 [%d/%d] Session VP calculated", processed, totalSymbols)
			} else {
				s.logger.Debug().
					Str("symbol", sym).
					Msgf("⚠️ [%d/%d] No session VP data", processed, totalSymbols)
			}
		}(symbol)
	}

	wg.Wait()

	s.logger.Info().
		Int("total_symbols", totalSymbols).
		Int("successful", int(successCount)).
		Int("failed", totalSymbols-int(successCount)).
		Msg("📈 Session VP analysis batch complete")

	return results
}

// analyzeSymbolSessionVP analyzes a single symbol for session-based VP.
// Creates VP for each trading session (Asia, London, NY) using the most recent session data.
func (s *Service) analyzeSymbolSessionVP(ctx context.Context, symbol string) *models.StructureVPCollection {
	// Calculate lookback period
	lookbackHours := s.config.SessionLookbackDays * 24
	endTime := time.Now().UTC()

	// Calculate how many candles we need based on timeframe
	var candlesNeeded int
	switch s.config.SessionTimeframe {
	case "15m":
		candlesNeeded = lookbackHours * 4
	case "1h":
		candlesNeeded = lookbackHours
	default:
		candlesNeeded = lookbackHours * 12 // For 5m candles: 12 per hour
	}
	if candlesNeeded > 1500 {
		candlesNeeded = 1500 // API limit
	}

	// Fetch candles for the lookback period
	candles, err := s.api.GetKlinesWithEndTime(ctx, symbol, s.config.SessionTimeframe, candlesNeeded, endTime.Unix())
	if err != nil {
		s.logger.Debug().Err(err).Str("symbol", symbol).Msg("Failed to fetch candles for session VP")
		return nil
	}

	if len(candles) < 50 {
		s.logger.Debug().Str("symbol", symbol).Int("candles", len(candles)).Msg("Insufficient candles for session VP")
		return nil
	}

	// Get current price
	currentPrice := candles[len(candles)-1].Close

	// Analyze each session - get last 10 sessions of each type for better visualization
	var structures []models.StructureVPCacheData
	const maxSessionsPerType = 10

	for _, session := range s.config.SessionDefinitions {
		if !session.Enabled {
			continue
		}

		// Find the last N completed sessions of this type
		sessionsList := s.findLastNSessions(candles, session, maxSessionsPerType)

		s.logger.Debug().
			Str("symbol", symbol).
			Str("session", session.Name).
			Int("sessions_found", len(sessionsList)).
			Msg("🔍 Finding sessions")

		for idx, sessionCandles := range sessionsList {
			if len(sessionCandles) < 10 {
				s.logger.Debug().
					Str("symbol", symbol).
					Str("session", session.Name).
					Int("idx", idx).
					Int("candles", len(sessionCandles)).
					Msg("⚠️ Skipping session - insufficient candles")
				continue
			}

			// Calculate VP for this session
			vpConfig := vp.Config{
				ValueAreaPct:    s.config.ValueAreaPct,
				NumLevels:       s.config.NumLevels,
				HVNMinVolumePct: s.config.HVNMinVolumePct,
				LVNMaxVolumePct: s.config.LVNMaxVolumePct,
				MinNodeLevels:   s.config.MinNodeLevels,
				SessionType:     "custom",
			}

			profile := vp.Calculate(sessionCandles, vpConfig)
			if profile == nil {
				s.logger.Debug().
					Str("symbol", symbol).
					Str("session", session.Name).
					Int("idx", idx).
					Msg("⚠️ VP calculation returned nil")
				continue
			}

			// Determine direction based on where current price is relative to POC
			direction := models.DirectionBullish
			if currentPrice < profile.POC {
				direction = models.DirectionBearish
			}

			// Get session time range from the actual candles
			sessionStart := sessionCandles[0].Timestamp
			sessionEnd := sessionCandles[len(sessionCandles)-1].Timestamp

			// Calculate session high/low
			sessionHigh := sessionCandles[0].High
			sessionLow := sessionCandles[0].Low
			for _, c := range sessionCandles {
				if c.High > sessionHigh {
					sessionHigh = c.High
				}
				if c.Low < sessionLow {
					sessionLow = c.Low
				}
			}

			// Log the most recent session (idx 0) with full details
			if idx == 0 {
				priceVsVAH := ((currentPrice - profile.VAH) / profile.VAH) * 100
				priceVsVAL := ((currentPrice - profile.VAL) / profile.VAL) * 100
				s.logger.Debug().
					Str("symbol", symbol).
					Str("session", session.Name).
					Str("direction", direction).
					Float64("poc", profile.POC).
					Float64("vah", profile.VAH).
					Float64("val", profile.VAL).
					Float64("current_price", currentPrice).
					Float64("price_vs_vah_pct", priceVsVAH).
					Float64("price_vs_val_pct", priceVsVAL).
					Time("start", sessionStart).
					Time("end", sessionEnd).
					Int("candles", len(sessionCandles)).
					Msg("📊 Latest session VP calculated")
			}

			// Create structure VP data for this session
			structureData := models.StructureVPCacheData{
				StructureID:     generateStructureID(symbol, sessionEnd, session.Name),
				Symbol:          symbol,
				StructureType:   "session",
				SessionName:     session.Name,
				Direction:       direction,
				StartTime:       sessionStart.Format(time.RFC3339),
				EndTime:         sessionEnd.Format(time.RFC3339),
				ZoneHigh:        sessionHigh,
				ZoneLow:         sessionLow,
				POC:             profile.POC,
				VAH:             profile.VAH,
				VAL:             profile.VAL,
				TotalVolume:     profile.TotalVolume,
				PriceLevels:     convertPriceLevels(profile.PriceLevels, profile.POC, profile.VAH, profile.VAL),
				ImpulsiveEndIdx: len(candles) - 1,
				CandlesInRange:  len(sessionCandles),
				CurrentPrice:    currentPrice,
				Timestamp:       time.Now().UTC().Format(time.RFC3339),
			}

			structures = append(structures, structureData)
		}
	}

	if len(structures) == 0 {
		return nil
	}

	// Count bullish/bearish structures
	bullishCount := 0
	bearishCount := 0
	for _, st := range structures {
		if st.Direction == models.DirectionBullish {
			bullishCount++
		} else {
			bearishCount++
		}
	}

	return &models.StructureVPCollection{
		Symbol:       symbol,
		Timestamp:    time.Now().UTC().Format(time.RFC3339),
		Timeframe:    s.config.SessionTimeframe,
		LookbackH:    s.config.SessionLookbackDays * 24,
		Structures:   structures,
		BullishCount: bullishCount,
		BearishCount: bearishCount,
		ActiveCount:  len(structures),
	}
}

// findLastNSessions finds candles from the last N sessions of the given type.
// Includes the current developing session (if active) plus completed sessions.
// Returns a slice of CandleSlice, each representing one session's candles.
// For ALL sessions (including developing): uses only first N minutes (SessionBuildMinutes) if configured
func (s *Service) findLastNSessions(candles models.CandleSlice, session config.SessionDefinition, maxSessions int) []models.CandleSlice {
	if len(candles) == 0 {
		return nil
	}

	now := time.Now().UTC()
	var result []models.CandleSlice

	// Find sessions by iterating backwards through days
	for daysBack := 0; daysBack <= s.config.SessionLookbackDays && len(result) < maxSessions; daysBack++ {
		targetDate := now.AddDate(0, 0, -daysBack)
		targetYear, targetMonth, targetDay := targetDate.Date()

		// Determine if this is a developing session (today and currently active)
		isDeveloping := false
		if daysBack == 0 {
			currentHour := now.Hour()

			// Check if session hasn't started yet today
			if session.StartHour < session.EndHour {
				// Normal session (e.g., 7-16)
				if currentHour < session.StartHour {
					continue // Session hasn't started yet today
				}
				// Check if we're currently in the session (developing)
				if currentHour >= session.StartHour && currentHour < session.EndHour {
					isDeveloping = true
				}
			} else {
				// Session crosses midnight - check if we're before start and after end
				if currentHour < session.EndHour {
					// We're in the early morning part of a midnight-crossing session
					isDeveloping = true
				} else if currentHour < session.StartHour {
					continue // Session hasn't started yet today
				} else {
					// We're in the evening part of a midnight-crossing session
					isDeveloping = true
				}
			}
		}

		// Calculate session start time for this date
		sessionStartTime := time.Date(targetYear, targetMonth, targetDay, session.StartHour, 0, 0, 0, time.UTC)

		// Filter candles for this specific date and session hours
		var sessionCandles models.CandleSlice
		for _, c := range candles {
			candleTime := c.Timestamp.UTC()
			candleYear, candleMonth, candleDay := candleTime.Date()
			candleHour := candleTime.Hour()

			// Check if candle is on the target date
			if candleYear != targetYear || candleMonth != targetMonth || candleDay != targetDay {
				continue
			}

			// Check if candle is within session hours
			inSession := false
			if session.StartHour < session.EndHour {
				if candleHour >= session.StartHour && candleHour < session.EndHour {
					inSession = true
				}
			} else {
				if candleHour >= session.StartHour || candleHour < session.EndHour {
					inSession = true
				}
			}

			if !inSession {
				continue
			}

			// For ALL sessions (including developing) with SessionBuildMinutes configured,
			// only include candles within the first N minutes
			if s.config.SessionBuildMinutes > 0 {
				minutesFromStart := int(candleTime.Sub(sessionStartTime).Minutes())
				if minutesFromStart >= s.config.SessionBuildMinutes {
					continue // Skip candles beyond the build window
				}
			}

			sessionCandles = append(sessionCandles, c)
		}

		// If we found enough candles for this session, add to result
		// Use lower threshold (5) for developing sessions to include partial data
		minCandles := 10
		if isDeveloping {
			minCandles = 5 // Allow developing sessions with fewer candles
		}
		if len(sessionCandles) >= minCandles {
			result = append(result, sessionCandles)
		}
	}

	return result
}
