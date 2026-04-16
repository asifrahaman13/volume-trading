// Package watchlist implements the Watchlist Service.
// It identifies symbols at key Volume Profile levels and publishes them to Redis
// for the Orderflow Service to monitor.
package watchlist

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/common"
	"golang.org/x/time/rate"
)

// ExecutionConfig holds configuration for watchlist service.
type ExecutionConfig struct {
	Timeframe               string
	AnalysisIntervalSeconds int
	WatchlistTTLSeconds     int // Watchlist entry expiry

	// Pattern detection
	PatternConfig models.PatternConfig

	// Market direction filters
	TradeBullishMarkets  bool
	TradeBearishMarkets  bool
	TradeRangedMarkets   bool
	RequireVerifiedZones bool

	// Zone source: "liquidation" (default) or "volumeprofile"
	ZoneSource string

	// Session-based breakout trading: only watch VAH/VAL levels (ignore POC, HVN, LVN)
	// Set to true for intraday session-based breakout trading
	BreakoutModeVAHVALOnly bool

	// API Rate Limiting
	APIRateLimiting config.APIRateLimitingConfig

	// Worker pool configuration
	MaxWorkers int

	// DryRun mode - only log stats without making Binance API calls
	DryRun bool

	CandleVolumeSignal config.CandleVolumeSignalConfig
}

// Service is the Watchlist Service.
// It identifies symbols at key Volume Profile levels and publishes them to Redis
// for the Orderflow Service to monitor.
type Service struct {
	config               ExecutionConfig
	exchangeName         string // Name of the exchange this service is running for
	symbols              []string
	redis                *repository.RedisRepository
	api                  interfaces.ExchangeAPI // Use centralized interface
	logger               *logger.Logger
	rateLimiter          *rate.Limiter // API rate limiter shared across all goroutines
	positionLimitChecker *common.PositionLimitChecker
	analysisCycleLock    *common.AnalysisCycleLock
}

type publishedSignalLog struct {
	Symbol      string
	Level       string
	SignalType  string
	Direction   string
	Entry       float64
	LevelPrice  float64
	RangeATR    float64
	VolumeMulti float64
}

// Compile-time interface verification
var _ interfaces.WatchlistService = (*Service)(nil)

// NewServiceForExchange creates a new Execution Service for a specific exchange.
// This is the primary constructor for creating execution services.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.ExchangeAPI,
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

	strategyCfg := cfg.Strategy.StrategyExecution

	// Build pattern config - simplified for orderflow-only approach
	patternCfg := models.PatternConfig{
		SLBufferPercent: strategyCfg.SLBufferPercent,
	}

	execCfg := ExecutionConfig{
		Timeframe:               strategyCfg.ExecutionTimeframe,
		AnalysisIntervalSeconds: cfg.Redis.ExecutionIntervalSeconds,
		WatchlistTTLSeconds:     strategyCfg.WatchlistTTLSeconds,
		PatternConfig:           patternCfg,
		TradeBullishMarkets:     strategyCfg.TradeBullishMarkets,
		TradeBearishMarkets:     strategyCfg.TradeBearishMarkets,
		TradeRangedMarkets:      strategyCfg.TradeRangedMarkets,
		RequireVerifiedZones:    strategyCfg.RequireVerifiedZones,
		ZoneSource:              strategyCfg.ZoneSource,
		BreakoutModeVAHVALOnly:  strategyCfg.BreakoutModeVAHVALOnly,
		APIRateLimiting:         strategyCfg.APIRateLimiting,
		MaxWorkers:              strategyCfg.MaxWorkers,
		DryRun:                  strategyCfg.DryRun,
		CandleVolumeSignal:      strategyCfg.CandleVolumeSignal,
	}

	// Initialize API rate limiter if enabled
	var rateLimiter *rate.Limiter
	if execCfg.APIRateLimiting.Enabled {
		rps := float64(execCfg.APIRateLimiting.RequestsPerSecond)
		burst := execCfg.APIRateLimiting.BurstCapacity
		rateLimiter = rate.NewLimiter(rate.Limit(rps), burst)
		log.Info().
			Float64("requests_per_second", rps).
			Int("burst_capacity", burst).
			Msg("API rate limiter enabled")
	} else {
		log.Info().Msg("API rate limiter disabled")
	}

	// Create position limit checker using shared config
	positionLimitChecker := common.NewPositionLimitChecker(api, cfg.PositionLimits.MaxOpenPositions, log)

	// Create distributed lock for analysis cycle coordination
	analysisCycleLock := common.NewAnalysisCycleLock(redis, "watchlist", 2*time.Minute, log)

	return &Service{
		config:               execCfg,
		symbols:              cfg.Market.Symbols,
		redis:                redis,
		api:                  api,
		logger:               log,
		rateLimiter:          rateLimiter,
		positionLimitChecker: positionLimitChecker,
		analysisCycleLock:    analysisCycleLock,
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}

// getActiveSymbolsWithData retrieves all symbols with Volume Profile data from Redis.
func (s *Service) getActiveSymbolsWithData(ctx context.Context) map[string]*models.LiquidationCacheDataFull {
	var symbols []string
	var err error

	// Choose data source based on ZoneSource config
	if s.config.ZoneSource == "volumeprofile" {
		symbols, err = s.getActiveVolumeProfileSymbols(ctx)
	} else {
		symbols, err = s.getActiveLiquidationSymbols(ctx)
	}

	if err != nil {
		s.logger.Error().Err(err).Str("zone_source", s.config.ZoneSource).Msg("Failed to get active symbols")
		return nil
	}

	if len(symbols) == 0 {
		s.logger.Debug().Str("zone_source", s.config.ZoneSource).Msg("No active symbols found")
		return nil
	}

	// Fetch zone data in parallel
	type result struct {
		symbol     string
		zoneData   *models.LiquidationCacheDataFull
		atKey      bool    // Whether price is at a key VP level (for orderflow filtering)
		levelType  string  // Which level: VAH, VAL, POC, HVN
		price      float64 // Current price
		levelPrice float64 // Price of the key level
		distPct    float64 // Distance to level as percentage
	}

	resultsChan := make(chan result, len(symbols))
	maxWorkers := s.config.MaxWorkers
	if maxWorkers > len(symbols) {
		maxWorkers = len(symbols)
	}

	jobs := make(chan string, len(symbols))
	var wg sync.WaitGroup

	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				var zoneData *models.LiquidationCacheDataFull
				atKeyLevel := false
				levelType := ""
				var currentPrice, levelPrice, distPct float64

				// Fetch the LATEST Volume Profile only (previous ones are likely mitigated)
				vpData, vpErr := s.getLatestVolumeProfile(ctx, symbol)
				if vpErr == nil && vpData != nil {
					// Get current price for conversion
					ticker, tickerErr := s.api.GetTicker(ctx, symbol)
					if tickerErr == nil && ticker != nil {
						currentPrice = ticker.GetLastPrice()

						// Use the latest profile for zone conversion
						zoneData = s.convertVPToLiquidationZones(vpData, currentPrice)

						// Check if price is near a key VP level
						if s.isPriceAtKeyVPLevel(vpData, currentPrice) {
							atKeyLevel = true
							levelType = s.getKeyLevelType(vpData, currentPrice)
							levelPrice = s.getKeyLevelPrice(vpData, levelType)
							if levelPrice > 0 {
								distPct = ((currentPrice - levelPrice) / levelPrice) * 100
							}
						}
					}
				}

				if zoneData != nil && len(zoneData.LiquidationZones) > 0 {
					// Mark whether this symbol should have orderflow checked
					zoneData.AtKeyLevel = atKeyLevel
					zoneData.VPLevelType = levelType
					resultsChan <- result{symbol: symbol, zoneData: zoneData, atKey: atKeyLevel, levelType: levelType, price: currentPrice, levelPrice: levelPrice, distPct: distPct}
				} else {
					resultsChan <- result{symbol: symbol, zoneData: nil, atKey: false, levelType: ""}
				}
			}
		}()
	}

	// Send jobs
	for _, symbol := range symbols {
		jobs <- symbol
	}
	close(jobs)

	// Wait for workers and close results channel
	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect results
	activeSymbols := make(map[string]*models.LiquidationCacheDataFull)

	// Track stats by level type (base level without session prefix)
	levelCounts := map[string]int{
		models.VPLevelPOC:    0,
		models.VPLevelVAH:    0,
		models.VPLevelVAL:    0,
		models.VPLevelHVNTop: 0,
		models.VPLevelHVNBot: 0,
		models.VPLevelLVNTop: 0,
		models.VPLevelLVNBot: 0,
	}
	var symbolsAtKeyLevels []string
	symbolLevelMap := make(map[string]string)       // symbol -> level type (with session prefix)
	symbolPriceMap := make(map[string]float64)      // symbol -> current price
	symbolLevelPriceMap := make(map[string]float64) // symbol -> level price
	symbolDistMap := make(map[string]float64)       // symbol -> distance %

	for r := range resultsChan {
		if r.zoneData != nil {
			activeSymbols[r.symbol] = r.zoneData
			if r.atKey {
				symbolsAtKeyLevels = append(symbolsAtKeyLevels, r.symbol)
				symbolLevelMap[r.symbol] = r.levelType
				symbolPriceMap[r.symbol] = r.price
				symbolLevelPriceMap[r.symbol] = r.levelPrice
				symbolDistMap[r.symbol] = r.distPct
				if r.levelType != "" {
					// Count by base level (without session prefix)
					baseLevel := models.GetBaseVPLevel(r.levelType)
					levelCounts[baseLevel]++
				}
			}
		}
	}

	// Log detailed summary
	s.logger.Info().
		Int("total_symbols", len(activeSymbols)).
		Int("at_key_levels", len(symbolsAtKeyLevels)).
		Int("at_VAH", levelCounts[models.VPLevelVAH]).
		Int("at_VAL", levelCounts[models.VPLevelVAL]).
		Int("at_POC", levelCounts[models.VPLevelPOC]).
		Int("at_HVN_TOP", levelCounts[models.VPLevelHVNTop]).
		Int("at_HVN_BOT", levelCounts[models.VPLevelHVNBot]).
		Int("at_LVN_TOP", levelCounts[models.VPLevelLVNTop]).
		Int("at_LVN_BOT", levelCounts[models.VPLevelLVNBot]).
		Msg("🎯 Symbols filtered for orderflow")

	return activeSymbols
}

// hasSignificantLVNAbove checks if there's an LVN above the given price with minimum size.
func (s *Service) hasSignificantLVNAbove(vp *models.VolumeProfileCacheData, price float64, minSize float64) bool {
	for _, lvn := range vp.LVNs {
		lvnSize := lvn.High - lvn.Low
		if lvn.Low > price && lvnSize >= minSize {
			return true
		}
	}
	return false
}

// hasSignificantLVNBelow checks if there's an LVN below the given price with minimum size.
func (s *Service) hasSignificantLVNBelow(vp *models.VolumeProfileCacheData, price float64, minSize float64) bool {
	for _, lvn := range vp.LVNs {
		lvnSize := lvn.High - lvn.Low
		if lvn.High < price && lvnSize >= minSize {
			return true
		}
	}
	return false
}

// hasHVNAbove checks if there's an HVN above the given price.
func (s *Service) hasHVNAbove(vp *models.VolumeProfileCacheData, price float64) bool {
	for _, hvn := range vp.HVNs {
		if hvn.Low > price {
			return true
		}
	}
	return false
}

// hasHVNBelow checks if there's an HVN below the given price.
func (s *Service) hasHVNBelow(vp *models.VolumeProfileCacheData, price float64) bool {
	for _, hvn := range vp.HVNs {
		if hvn.High < price {
			return true
		}
	}
	return false
}

// isPriceAtKeyVPLevel checks if the current price is near a key VP level.
func (s *Service) isPriceAtKeyVPLevel(vp *models.VolumeProfileCacheData, currentPrice float64) bool {
	return s.getKeyLevelType(vp, currentPrice) != ""
}

// getKeyLevelType returns which key VP level the price is at (for logging).
// For session-based VP, returns "SessionName_Level" (e.g., "London_VAH", "NY_VAL").
func (s *Service) getKeyLevelType(vp *models.VolumeProfileCacheData, currentPrice float64) string {
	if vp == nil || currentPrice <= 0 {
		return ""
	}

	threshold := currentPrice * 0.0015 // 0.15% threshold for "at the level"
	minLVNSize := currentPrice * 0.005

	// Helper to format level with session name prefix
	formatLevel := func(level string) string {
		if vp.SessionName != "" {
			return vp.SessionName + "_" + level
		}
		return level
	}

	// For breakout mode (session-based intraday), only check VAH/VAL with directional filter
	// This filters for breakout setups where price is testing the edge of value area
	if s.config.BreakoutModeVAHVALOnly {
		tinyBuffer := currentPrice * 0.0003 // 0.03% buffer for "right at" the level
		maxDistance := currentPrice * 0.003 // 0.3% max distance from level

		// VAH: Price must be AT or ABOVE VAH (not below), but within max distance
		// For LONG setups - price breaking out above value area high, expecting continuation up
		if vp.VAH > 0 {
			if currentPrice >= vp.VAH-tinyBuffer && currentPrice <= vp.VAH+maxDistance {
				return formatLevel(models.VPLevelVAH)
			}
		}

		// VAL: Price must be AT or BELOW VAL (not above), but within max distance
		// For SHORT setups - price breaking out below value area low, expecting continuation down
		if vp.VAL > 0 {
			if currentPrice <= vp.VAL+tinyBuffer && currentPrice >= vp.VAL-maxDistance {
				return formatLevel(models.VPLevelVAL)
			}
		}
		return ""
	}

	// Standard mode: check all levels (both sides of threshold)
	if vp.POC > 0 && abs(currentPrice-vp.POC) <= threshold {
		return formatLevel(models.VPLevelPOC)
	}
	if vp.VAH > 0 && abs(currentPrice-vp.VAH) <= threshold {
		return formatLevel(models.VPLevelVAH)
	}
	if vp.VAL > 0 && abs(currentPrice-vp.VAL) <= threshold {
		return formatLevel(models.VPLevelVAL)
	}
	for _, hvn := range vp.HVNs {
		if abs(currentPrice-hvn.High) <= threshold && s.hasSignificantLVNAbove(vp, hvn.High, minLVNSize) {
			return formatLevel(models.VPLevelHVNTop)
		}
		if abs(currentPrice-hvn.Low) <= threshold && s.hasSignificantLVNBelow(vp, hvn.Low, minLVNSize) {
			return formatLevel(models.VPLevelHVNBot)
		}
	}
	for _, lvn := range vp.LVNs {
		lvnSize := lvn.High - lvn.Low
		if lvnSize >= minLVNSize {
			if abs(currentPrice-lvn.High) <= threshold && s.hasHVNAbove(vp, lvn.High) {
				return formatLevel(models.VPLevelLVNTop)
			}
			if abs(currentPrice-lvn.Low) <= threshold && s.hasHVNBelow(vp, lvn.Low) {
				return formatLevel(models.VPLevelLVNBot)
			}
		}
	}
	return ""
}

// getKeyLevelPrice returns the price of the specified key level.
func (s *Service) getKeyLevelPrice(vp *models.VolumeProfileCacheData, levelType string) float64 {
	if vp == nil {
		return 0
	}

	// Extract base level from session-prefixed level using models helper
	baseLevel := models.GetBaseVPLevel(levelType)

	switch baseLevel {
	case models.VPLevelPOC:
		return vp.POC
	case models.VPLevelVAH:
		return vp.VAH
	case models.VPLevelVAL:
		return vp.VAL
	case models.VPLevelHVNTop:
		for _, hvn := range vp.HVNs {
			return hvn.High
		}
	case models.VPLevelHVNBot:
		for _, hvn := range vp.HVNs {
			return hvn.Low
		}
	case models.VPLevelLVNTop:
		for _, lvn := range vp.LVNs {
			return lvn.High
		}
	case models.VPLevelLVNBot:
		for _, lvn := range vp.LVNs {
			return lvn.Low
		}
	}
	return 0
}

// formatPrice formats a price for display in the table.
func (s *Service) formatPrice(price float64) string {
	if price == 0 {
		return "--"
	}
	if price < 0.0001 {
		return fmt.Sprintf("%.8f", price)
	}
	if price < 0.01 {
		return fmt.Sprintf("%.6f", price)
	}
	if price < 1 {
		return fmt.Sprintf("%.4f", price)
	}
	if price < 100 {
		return fmt.Sprintf("%.3f", price)
	}
	return fmt.Sprintf("%.2f", price)
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// RunAnalysisCycle runs one complete analysis cycle.
// It identifies direct candle/volume signals at session VAH/VAL levels and publishes them for execution.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	startTime := time.Now()
	cycleID := startTime.Unix()

	// Start trace span for the watchlist cycle
	tracer := otel.Tracer("watchlist-service")
	ctx, span := tracer.Start(ctx, "watchlist.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	// Try to acquire distributed lock
	acquired, err := s.analysisCycleLock.TryAcquire(ctx)
	if err != nil {
		s.logger.Warn().Err(err).Msg("Failed to check analysis cycle lock")
	} else if !acquired {
		span.SetAttributes(attribute.Bool("skipped.lock_held", true))
		return nil
	}
	defer func() {
		if acquired {
			_ = s.analysisCycleLock.Release(ctx)
		}
	}()

	s.logger.Info().Msg("🔄 Starting watchlist analysis cycle")

	// Check max open positions limit early
	if s.positionLimitChecker.ShouldSkipCycle(ctx, span) {
		return nil
	}

	// Get active symbols WITH their zone data
	activeSymbolsData := s.getActiveSymbolsWithData(ctx)
	s.logger.Info().Int("symbols_with_zones", len(activeSymbolsData)).Msg("🎯 Active symbols")
	span.SetAttributes(attribute.Int("symbols.active", len(activeSymbolsData)))

	signalsPublished := 0
	var publishedSignals []publishedSignalLog
	for symbol, zoneData := range activeSymbolsData {
		if zoneData == nil || !zoneData.AtKeyLevel || zoneData.VPLevelType == "" {
			continue
		}

		vpData, err := s.getLatestVolumeProfile(ctx, symbol)
		if err != nil || vpData == nil {
			continue
		}

		signal, err := s.buildCandleVolumeSignal(ctx, symbol, zoneData, vpData)
		if err != nil {
			s.logger.Debug().Err(err).Str("symbol", symbol).Msg("Signal evaluation skipped")
			continue
		}
		if signal == nil {
			continue
		}

		if err := s.publishSignal(ctx, signal); err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to publish watchlist signal")
			continue
		}
		signalsPublished++
		publishedSignals = append(publishedSignals, publishedSignalLog{
			Symbol:      signal.Symbol,
			Level:       signal.MarketStructure,
			SignalType:  signal.CandleSignal.SignalType,
			Direction:   signal.Direction,
			Entry:       signal.CandleSignal.EntryPrice,
			LevelPrice:  signal.CandleSignal.TriggerLevel,
			RangeATR:    signal.CandleSignal.ATRMultiplier,
			VolumeMulti: signal.CandleSignal.VolumeMultiplier,
		})
	}

	s.logPublishedSignalsTable(publishedSignals)

	cycleTime := time.Since(startTime)
	s.logger.Info().
		Int("total_symbols_with_vp", len(activeSymbolsData)).
		Int("signals_published", signalsPublished).
		Str("duration", cycleTime.String()).
		Msg("✅ Cycle completed - direct watchlist signals published")

	s.logCycleComplete(cycleID, cycleTime, len(activeSymbolsData))
	return nil
}

func (s *Service) logPublishedSignalsTable(signals []publishedSignalLog) {
	if len(signals) == 0 {
		s.logger.Info().Msg("No breakout signals published in this cycle")
		return
	}

	s.logger.Info().Msg("")
	s.logger.Info().Msg("┌──────────────────┬──────────────┬────────────────┬─────────┬──────────────┬──────────────┬──────────┬──────────┐")
	s.logger.Info().Msg("│ Symbol           │ Level        │ Signal Type    │ Side    │ Entry        │ Level Price  │ ATR x    │ Vol x    │")
	s.logger.Info().Msg("├──────────────────┼──────────────┼────────────────┼─────────┼──────────────┼──────────────┼──────────┼──────────┤")
	for _, sig := range signals {
		s.logger.Info().Msgf(
			"│ %-16s │ %-12s │ %-14s │ %-7s │ %12s │ %12s │ %8.2f │ %8.2f │",
			sig.Symbol,
			sig.Level,
			sig.SignalType,
			sig.Direction,
			s.formatPrice(sig.Entry),
			s.formatPrice(sig.LevelPrice),
			sig.RangeATR,
			sig.VolumeMulti,
		)
	}
	s.logger.Info().Msg("└──────────────────┴──────────────┴────────────────┴─────────┴──────────────┴──────────────┴──────────┴──────────┘")
	s.logger.Info().Msgf("Total published signals: %d", len(signals))
	s.logger.Info().Msg("")
}

func (s *Service) buildCandleVolumeSignal(
	ctx context.Context,
	symbol string,
	zoneData *models.LiquidationCacheDataFull,
	vpData *models.VolumeProfileCacheData,
) (*models.WatchlistCacheData, error) {
	cfg := s.config.CandleVolumeSignal
	if !cfg.Enabled {
		return nil, nil
	}

	volumeLookback := cfg.VolumeAvgPeriod
	if volumeLookback <= 0 {
		volumeLookback = 20
	}
	atrPeriod := cfg.ATRPeriod
	if atrPeriod <= 0 {
		atrPeriod = 14
	}
	atrThreshold := cfg.ATRMultiplierThreshold
	if atrThreshold <= 0 {
		atrThreshold = 1.5
	}
	volumeThreshold := cfg.VolumeMultiplierMin
	if volumeThreshold <= 0 {
		volumeThreshold = 1.3
	}

	limit := int(math.Max(float64(volumeLookback), float64(atrPeriod))) + 2
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, limit, true)
	if err != nil {
		return nil, err
	}
	if len(candles) < 2 {
		return nil, nil
	}

	signalCandle := candles[len(candles)-1]
	history := candles[:len(candles)-1]
	if len(history) < volumeLookback {
		return nil, nil
	}

	atrSeries := core.CalculateATR(candles, atrPeriod)
	if len(atrSeries) < 2 {
		return nil, nil
	}
	atrValue := atrSeries[len(atrSeries)-2]
	if atrValue <= 0 {
		return nil, nil
	}

	avgVolume := 0.0
	volumeWindow := history[len(history)-volumeLookback:]
	for _, candle := range volumeWindow {
		avgVolume += candle.Volume
	}
	avgVolume /= float64(len(volumeWindow))
	if avgVolume <= 0 {
		return nil, nil
	}

	candleRange := signalCandle.Range()
	rangeATRMult := candleRange / atrValue
	volumeMult := signalCandle.Volume / avgVolume

	if rangeATRMult < atrThreshold || volumeMult < volumeThreshold {
		return nil, nil
	}

	vpLevelType := models.GetBaseVPLevel(zoneData.VPLevelType)
	var (
		direction    string
		triggerLevel float64
		zoneType     string
		levelName    string
	)

	switch {
	case vpLevelType == models.VPLevelVAH &&
		signalCandle.IsBullish() &&
		signalCandle.Open <= vpData.VAH &&
		signalCandle.Close > vpData.VAH:
		direction = models.TradeSideLong
		triggerLevel = vpData.VAH
		zoneType = models.ZoneTypeResistance
		levelName = models.VPLevelVAH
	case vpLevelType == models.VPLevelVAL &&
		signalCandle.IsBearish() &&
		signalCandle.Open >= vpData.VAL &&
		signalCandle.Close < vpData.VAL:
		direction = models.TradeSideShort
		triggerLevel = vpData.VAL
		zoneType = models.ZoneTypeSupport
		levelName = models.VPLevelVAL
	default:
		return nil, nil
	}

	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(s.config.WatchlistTTLSeconds) * time.Second)
	if s.config.WatchlistTTLSeconds <= 0 {
		expiresAt = now.Add(10 * time.Minute)
	}

	s.logger.Info().
		Str("symbol", symbol).
		Str("direction", direction).
		Str("vp_level", zoneData.VPLevelType).
		Float64("entry", signalCandle.Close).
		Float64("trigger_level", triggerLevel).
		Float64("range_atr_mult", rangeATRMult).
		Float64("volume_mult", volumeMult).
		Msg("📌 Candle/volume signal detected")

	return &models.WatchlistCacheData{
		Symbol:          symbol,
		Direction:       direction,
		MarketStructure: zoneData.VPLevelType,
		Zone: models.WatchlistZoneData{
			Low:     triggerLevel,
			High:    triggerLevel,
			Type:    zoneType,
			ZoneIdx: 0,
		},
		CandleSignal: &models.WatchlistCandleSignalData{
			SignalType:         "breakout_signal",
			Direction:          direction,
			EntryPrice:         signalCandle.Close,
			TriggerLevel:       triggerLevel,
			VPLevelType:        levelName,
			Timestamp:          signalCandle.Timestamp.UTC().Format(time.RFC3339),
			CandleOpen:         signalCandle.Open,
			CandleHigh:         signalCandle.High,
			CandleLow:          signalCandle.Low,
			CandleClose:        signalCandle.Close,
			CandleRange:        candleRange,
			CandleVolume:       signalCandle.Volume,
			AverageVolume:      avgVolume,
			VolumeMultiplier:   volumeMult,
			ATR:                atrValue,
			ATRMultiplier:      rangeATRMult,
			VolumeLookback:     volumeLookback,
			ATRPeriod:          atrPeriod,
			CrossedValueArea:   true,
			ConfirmationReason: fmt.Sprintf("%s candle crossed %s with %.2fx ATR range and %.2fx volume", direction, levelName, rangeATRMult, volumeMult),
		},
		Timestamp:        now.Format(time.RFC3339),
		ExpiresAt:        expiresAt.Format(time.RFC3339),
		Timeframe:        s.config.Timeframe,
		SessionStartTime: vpData.SessionStart,
	}, nil
}

func (s *Service) publishSignal(ctx context.Context, signal *models.WatchlistCacheData) error {
	if signal == nil {
		return nil
	}

	ttl := time.Duration(s.config.WatchlistTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}

	data, err := json.Marshal(signal)
	if err != nil {
		return fmt.Errorf("marshal signal: %w", err)
	}

	key := s.redis.BuildKey("watchlist", signal.Symbol)
	if err := s.redis.Set(ctx, key, string(data), ttl); err != nil {
		return fmt.Errorf("set watchlist signal: %w", err)
	}

	channel := s.redis.BuildKey("watchlist", "signals:update")
	if err := s.redis.Publish(ctx, channel, string(data)); err != nil {
		s.logger.Debug().Err(err).Str("symbol", signal.Symbol).Msg("Failed to publish realtime signal")
	}

	return nil
}

// logCycleComplete logs the final cycle completion with total time prominently.
func (s *Service) logCycleComplete(cycleID int64, cycleTime time.Duration, symbolCount int) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().
		Int64("cycle_id", cycleID).
		Int("symbols_processed", symbolCount).
		Str("total_time", cycleTime.String()).
		Float64("total_seconds", cycleTime.Seconds()).
		Msg("✅ CYCLE COMPLETE")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().Msg("")
}

// Run runs the watchlist service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}

	s.logger.Info().Msg("🎯 Starting Watchlist Service")
	s.logger.Info().Int("interval_seconds", intervalSeconds).Msg("   Interval")
	s.logger.Info().Msg("   Publishes direct candle/volume signals to Redis for Execution Service")
	s.logger.Info().Msg("================================================================================")

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	// Run first cycle immediately
	if err := s.RunAnalysisCycle(ctx); err != nil {
		s.logger.Error().Err(err).Msg("Analysis cycle failed")
	}

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("🛑 Service stopped")
			return ctx.Err()
		case <-ticker.C:
			if err := s.RunAnalysisCycle(ctx); err != nil {
				s.logger.Error().Err(err).Msg("Analysis cycle failed")
			}
		}
	}
}

// getLatestVolumeProfile retrieves the latest (most recent) Structure VP data for a symbol from Redis.
// Only returns the latest structure since previous ones are likely mitigated.
func (s *Service) getLatestVolumeProfile(ctx context.Context, symbol string) (*models.VolumeProfileCacheData, error) {
	// Get structure VP data for this symbol
	key := s.redis.BuildKey("structurevp", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}

	var svpData models.StructureVPCollection
	if err := json.Unmarshal([]byte(data), &svpData); err != nil {
		return nil, err
	}

	// No structures available
	if len(svpData.Structures) == 0 {
		return nil, nil
	}

	// Find the LATEST structure by parsing start_time (structures are NOT ordered by time)
	var latestStructure *models.StructureVPCacheData
	var latestTime time.Time
	for i := range svpData.Structures {
		st := &svpData.Structures[i]
		if startTime, err := time.Parse(time.RFC3339, st.StartTime); err == nil {
			if latestStructure == nil || startTime.After(latestTime) {
				latestTime = startTime
				latestStructure = st
			}
		}
	}

	if latestStructure == nil {
		// Fallback to last element if time parsing fails
		latestStructure = &svpData.Structures[len(svpData.Structures)-1]
	}

	vpData := &models.VolumeProfileCacheData{
		Symbol:       svpData.Symbol,
		Timestamp:    latestStructure.Timestamp,
		Timeframe:    svpData.Timeframe,
		POC:          latestStructure.POC,
		VAH:          latestStructure.VAH,
		VAL:          latestStructure.VAL,
		CurrentPrice: latestStructure.CurrentPrice,
		PriceLevels:  latestStructure.PriceLevels,
		TotalVolume:  latestStructure.TotalVolume,
		ValueAreaPct: latestStructure.ValueAreaPct,
		SessionType:  latestStructure.StructureType,
		SessionName:  latestStructure.SessionName,
		SessionStart: latestStructure.StartTime,
		SessionEnd:   latestStructure.EndTime,
	}

	// Set price context
	if vpData.CurrentPrice > vpData.VAH {
		vpData.PriceRelativeToVA = models.PriceContextAboveVA
	} else if vpData.CurrentPrice < vpData.VAL {
		vpData.PriceRelativeToVA = models.PriceContextBelowVA
	} else {
		vpData.PriceRelativeToVA = models.PriceContextInsideVA
	}

	return vpData, nil
}

// convertVPToLiquidationZones converts Volume Profile data to liquidation zone format.
// This allows the existing watchlist logic to work with VP-based zones.
func (s *Service) convertVPToLiquidationZones(vp *models.VolumeProfileCacheData, currentPrice float64) *models.LiquidationCacheDataFull {
	if vp == nil {
		return nil
	}

	var zones []models.LiquidationZoneCacheData

	// Determine direction based on price position relative to Value Area
	direction := models.DirectionRanged
	if currentPrice > vp.VAH {
		direction = models.DirectionBullish // Price above VA = bullish
	} else if currentPrice < vp.VAL {
		direction = models.DirectionBearish // Price below VA = bearish
	}

	// VAH as resistance zone
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.VAH - vp.TickSize*2,
		High:      vp.VAH + vp.TickSize*2,
		RawLow:    vp.VAH - vp.TickSize*2,
		RawHigh:   vp.VAH + vp.TickSize*2,
		Type:      models.ZoneTypeResistance,
		Direction: models.DirectionBearish,
		Origin:    models.VPLevelVAH,
		LastPrice: currentPrice,
	})

	// VAL as support zone
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.VAL - vp.TickSize*2,
		High:      vp.VAL + vp.TickSize*2,
		RawLow:    vp.VAL - vp.TickSize*2,
		RawHigh:   vp.VAL + vp.TickSize*2,
		Type:      models.ZoneTypeSupport,
		Direction: models.DirectionBullish,
		Origin:    models.VPLevelVAL,
		LastPrice: currentPrice,
	})

	// POC as neutral zone (can act as both S/R)
	pocZoneType := models.ZoneTypeSupport
	pocDirection := models.DirectionBullish
	if currentPrice < vp.POC {
		pocZoneType = models.ZoneTypeResistance
		pocDirection = models.DirectionBearish
	}
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.POC - vp.TickSize,
		High:      vp.POC + vp.TickSize,
		RawLow:    vp.POC - vp.TickSize,
		RawHigh:   vp.POC + vp.TickSize,
		Type:      pocZoneType,
		Direction: pocDirection,
		Origin:    models.VPLevelPOC,
		LastPrice: currentPrice,
	})

	// HVNs as S/R zones
	for _, hvn := range vp.HVNs {
		zoneType := models.ZoneTypeSupport
		zoneDir := models.DirectionBullish
		if hvn.Price > currentPrice {
			zoneType = models.ZoneTypeResistance
			zoneDir = models.DirectionBearish
		}
		zones = append(zones, models.LiquidationZoneCacheData{
			Low:       hvn.Low,
			High:      hvn.High,
			RawLow:    hvn.Low,
			RawHigh:   hvn.High,
			Type:      zoneType,
			Direction: zoneDir,
			Origin:    "HVN",
			LastPrice: currentPrice,
		})
	}

	return &models.LiquidationCacheDataFull{
		Symbol:           vp.Symbol,
		Direction:        direction,
		LiquidationZones: zones,
		Timestamp:        vp.Timestamp,
		Timeframe:        vp.Timeframe,
		CurrentPrice:     currentPrice,
	}
}

// getActiveVolumeProfileSymbols returns all symbols with active Structure VP data.
func (s *Service) getActiveVolumeProfileSymbols(ctx context.Context) ([]string, error) {
	// Use structurevp keys instead of volumeprofile
	pattern := s.redis.BuildKey("structurevp", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("structurevp") + ":"
	var symbols []string
	for _, key := range keys {
		if len(key) > len(prefix) {
			symbols = append(symbols, key[len(prefix):])
		}
	}
	return symbols, nil
}

// getActiveLiquidationSymbols returns all symbols with active liquidation zones.
func (s *Service) getActiveLiquidationSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey("liquidation", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("liquidation") + ":"
	var symbols []string
	for _, key := range keys {
		if len(key) > len(prefix) {
			symbols = append(symbols, key[len(prefix):])
		}
	}
	return symbols, nil
}
