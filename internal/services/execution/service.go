// Package execution implements the Execution Service.
// It monitors symbols from the watchlist and places market orders on orderflow confirmation.
package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core/cvd"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/common"
)

// ExecutionConfig holds configuration for the execution service.
type ExecutionConfig struct {
	Enabled          bool
	ExecutionEnabled bool

	// Timeframe settings
	HTFTimeframe       string // Higher timeframe for liquidation zones (e.g., "4h")
	WatchlistTimeframe string // Watchlist/POI timeframe (e.g., "5m")
	LTFTimeframe       string // Entry/execution timeframe (e.g., "1m")
	LTFCandles         int    // Number of candles to fetch for CHOCH detection

	// CHOCH detection settings
	CHOCHSwingLookback          int     // Swing lookback for BOS validation
	CHOCHInternalRetracementPct float64 // Min retracement % for valid internal level (0.5 = 50%)
	CHOCHMaxAgeCandles          int     // Max age of CHOCH to be valid
	CHOCHPOIZoneFibLevel        float64 // POI Zone Fibonacci level (0.382 = 38.2%)

	// CVD confirmation settings
	CVDConfirmationEnabled bool   // Enable CVD slope confirmation
	CVDLookbackCandles     int    // Number of candles for CVD slope calculation (default: 5)
	CVDTimeframe           string // Timeframe for CVD calculation (default: "15m")

	// Order execution
	OrderType            string
	TradeCooldownEnabled bool
	TradeCooldownMinutes int

	// SL/TP
	SLPercent       float64 // Stop loss distance as % of entry (e.g., 1.0 = 1%)
	TPPercent       float64 // Take profit distance as % of entry (e.g., 3.0 = 3%)
	SLBufferPercent float64
	UseWatchlistTP  bool

	// Risk management
	Leverage           int
	MaxRiskPerTradePct float64 // Max risk per trade as % of account equity (e.g., 1.0 = 1%)
	MaxPositionPct     float64 // Max position size as % of equity (e.g., 0.95 = 95%)
	MinRiskRewardRatio float64
	MinSLDistancePct   float64
	MaxTPDistancePct   float64
	TradingFeePercent  float64

	// Worker pool configuration
	MaxWorkers int

	// Session-based trading filter
	SessionTradingEnabled bool                       // Only trade during defined sessions
	SessionDefinitions    []config.SessionDefinition // Session definitions (Asia, London, NY)
}

// Service implements the execution service.
type Service struct {
	config               ExecutionConfig
	exchangeName         string
	redis                *repository.RedisRepository
	api                  interfaces.ExchangeAPI
	logger               *logger.Logger
	positionLimitChecker *common.PositionLimitChecker
	notificationService  interfaces.NotificationService
	cvdCalculator        *cvd.Calculator // CVD calculator for confirmation
}

// Compile-time interface verification
var _ interfaces.ExecutionService = (*Service)(nil)

// NewServiceForExchange creates a new watcher service for a specific exchange.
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

	// Build execution config from strategy.watcher (using same config section)
	watcher := cfg.Strategy.Watcher
	execCfg := ExecutionConfig{
		Enabled:                     watcher.Enabled,
		ExecutionEnabled:            watcher.ExecutionEnabled,
		HTFTimeframe:                cfg.Redis.AnalysisTimeframe,                   // From direction service config
		WatchlistTimeframe:          cfg.Strategy.StrategyExecution.CHOCHTimeframe, // From watchlist service config
		LTFTimeframe:                watcher.LTFTimeframe,
		LTFCandles:                  watcher.LTFCandles,
		CHOCHSwingLookback:          watcher.CHOCHSwingLookback,
		CHOCHInternalRetracementPct: watcher.CHOCHInternalRetracementPct,
		CHOCHMaxAgeCandles:          watcher.CHOCHMaxAgeCandles,
		CHOCHPOIZoneFibLevel:        watcher.CHOCHPOIZoneFibLevel,
		CVDConfirmationEnabled:      watcher.CVDConfirmationEnabled,
		CVDLookbackCandles:          watcher.CVDLookbackCandles,
		CVDTimeframe:                watcher.CVDTimeframe,
		OrderType:                   watcher.OrderType,
		TradeCooldownEnabled:        watcher.TradeCooldownEnabled,
		TradeCooldownMinutes:        watcher.TradeCooldownMinutes,
		SLPercent:                   watcher.SLPercent,
		TPPercent:                   watcher.TPPercent,
		SLBufferPercent:             watcher.SLBufferPercent,
		UseWatchlistTP:              watcher.UseWatchlistTP,
		Leverage:                    cfg.RiskManagement.Leverage,
		MaxRiskPerTradePct:          cfg.RiskManagement.MaxRiskPerTradePct,
		MaxPositionPct:              cfg.RiskManagement.MaxPositionPct,
		MinRiskRewardRatio:          cfg.RiskManagement.MinRiskRewardRatio,
		MinSLDistancePct:            cfg.RiskManagement.MinSLDistancePct,
		MaxTPDistancePct:            cfg.RiskManagement.MaxTPDistancePct,
		TradingFeePercent:           cfg.RiskManagement.TradingFeePercent,
		MaxWorkers:                  watcher.MaxWorkers,
		SessionTradingEnabled:       watcher.SessionTradingEnabled,
	}

	// Load session definitions if VolumeProfile config exists
	if cfg.VolumeProfile != nil {
		execCfg.SessionDefinitions = cfg.VolumeProfile.SessionDefinitions
	}

	// Set CVD defaults if not configured
	if execCfg.CVDLookbackCandles <= 0 {
		execCfg.CVDLookbackCandles = 5
	}
	if execCfg.CVDTimeframe == "" {
		execCfg.CVDTimeframe = "15m"
	}

	// Create position limit checker using shared config
	positionLimitChecker := common.NewPositionLimitChecker(api, cfg.PositionLimits.MaxOpenPositions, log)

	// Create CVD calculator with Binance provider
	binanceCfg := cfg.GetBinanceConfigWithDefaults()
	binanceProvider := exchange.NewBinanceOrderflowProviderWithConfig(
		"",
		time.Duration(binanceCfg.RequestTimeoutSecs)*time.Second,
		binanceCfg.RateLimitPerSec,
	)
	cvdCalc := cvd.NewCalculator(binanceProvider)

	return &Service{
		config:               execCfg,
		exchangeName:         exchangeName,
		redis:                redis,
		api:                  api,
		logger:               log,
		positionLimitChecker: positionLimitChecker,
		cvdCalculator:        cvdCalc,
	}, nil
}

// SetNotificationService sets the notification service for trade alerts.
func (s *Service) SetNotificationService(ns interfaces.NotificationService) {
	s.notificationService = ns
}

// Run executes the execution service using real-time pub/sub for ultra-low latency.
// It subscribes to the orderflow signals channel and executes trades immediately.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if !s.config.Enabled {
		s.logger.Debug().Msg("Execution service disabled")
		return nil
	}

	// Log session trading config
	if s.config.SessionTradingEnabled {
		sessionNames := make([]string, 0)
		for _, sess := range s.config.SessionDefinitions {
			if sess.Enabled {
				sessionNames = append(sessionNames, fmt.Sprintf("%s(%02d:00-%02d:00 UTC)", sess.Name, sess.StartHour, sess.EndHour))
			}
		}
		s.logger.Info().
			Strs("sessions", sessionNames).
			Msg("🕐 Session trading filter ENABLED - only trading during active sessions")

		currentSession := s.getCurrentSession()
		if currentSession != "" {
			s.logger.Info().Str("current_session", currentSession).Msg("📍 Currently in active session")
		} else {
			s.logger.Warn().Msg("⚠️ Currently OUTSIDE trading sessions - no trades will be executed")
		}
	}

	// Subscribe to orderflow signals channel for real-time execution
	channel := s.redis.BuildKey("orderflow", "signals:update")
	msgChan, cleanup, err := s.redis.Subscribe(ctx, channel)
	if err != nil {
		return fmt.Errorf("failed to subscribe to orderflow signals: %w", err)
	}
	defer cleanup()

	s.logger.Info().Str("channel", channel).Msg("🚀 Execution service started (real-time pub/sub)")

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("Execution service shutting down...")
			return ctx.Err()

		case msg, ok := <-msgChan:
			if !ok {
				s.logger.Warn().Msg("Subscription channel closed, reconnecting...")
				time.Sleep(time.Second)
				msgChan, cleanup, err = s.redis.Subscribe(ctx, channel)
				if err != nil {
					s.logger.Error().Err(err).Msg("Failed to reconnect to orderflow signals")
					continue
				}
				continue
			}

			// Process the signal immediately
			s.handleRealtimeSignal(ctx, msg)
		}
	}
}

// handleRealtimeSignal processes a real-time orderflow signal from pub/sub.
func (s *Service) handleRealtimeSignal(ctx context.Context, msg string) {
	startTime := time.Now()

	// Parse the watchlist data from the message
	var watchlistData models.WatchlistCacheData
	if err := json.Unmarshal([]byte(msg), &watchlistData); err != nil {
		s.logger.Error().Err(err).Msg("Failed to parse orderflow signal")
		return
	}

	symbol := watchlistData.Symbol
	log := s.logger.WithSymbol(symbol)

	log.Info().
		Str("direction", watchlistData.Direction).
		Str("vp_level", watchlistData.MarketStructure).
		Msg("⚡ REALTIME signal received!")

	// Session-based trading filter
	if s.config.SessionTradingEnabled {
		currentSession := s.getCurrentSession()
		if currentSession == "" {
			log.Debug().
				Str("vp_level", watchlistData.MarketStructure).
				Msg("⏭️ Skipping - outside trading sessions")
			return
		}

		// Check if signal's VP matches current session
		if !s.isSignalForCurrentSession(watchlistData.MarketStructure) {
			log.Debug().
				Str("current_session", currentSession).
				Str("signal_vp", watchlistData.MarketStructure).
				Msg("⏭️ Skipping - signal VP not for current session")
			return
		}

		log.Debug().
			Str("current_session", currentSession).
			Str("signal_vp", watchlistData.MarketStructure).
			Msg("✅ Session filter passed")
	}

	// Check max open positions limit
	tracer := otel.Tracer("execution-service")
	ctx, span := tracer.Start(ctx, "execution.realtime",
		trace.WithAttributes(
			attribute.String("symbol", symbol),
			attribute.String("direction", watchlistData.Direction),
		),
	)
	defer span.End()

	if s.positionLimitChecker.ShouldSkipCycle(ctx, span) {
		log.Debug().Msg("Skipping - position limit reached")
		return
	}

	// Check cooldown
	cooldownActive, err := s.isTradeCooldownActive(ctx, symbol)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to check cooldown")
	}
	if cooldownActive {
		log.Debug().Msg("Skipping - cooldown active")
		return
	}

	// Check if we already have a position
	positions, err := s.api.GetOpenPositions(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to check positions")
	}
	for _, pos := range positions {
		if posSymbol, ok := pos["symbol"].(string); ok && posSymbol == symbol {
			log.Debug().Msg("Skipping - already have position")
			return
		}
	}

	// Execute the trade immediately
	s.executeFromWatchlistData(ctx, symbol, &watchlistData, log)

	latency := time.Since(startTime)
	log.Info().
		Dur("latency", latency).
		Msg("⚡ REALTIME execution complete")
}

// executeFromWatchlistData executes a trade from watchlist data (used by realtime mode).
func (s *Service) executeFromWatchlistData(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	if watchlistData.Orderflow == nil {
		log.Warn().Msg("No orderflow data in signal")
		return
	}

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to get ticker")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade side
	tradeSide := models.TradeSideLong
	if watchlistData.Direction == string(models.DirectionShort) {
		tradeSide = models.TradeSideShort
	}

	// CVD Confirmation Check
	log.Debug().
		Bool("cvd_enabled", s.config.CVDConfirmationEnabled).
		Bool("cvd_calculator_exists", s.cvdCalculator != nil).
		Msg("CVD confirmation config check")

	if s.config.CVDConfirmationEnabled && s.cvdCalculator != nil {
		cvdConfirmed, cvdInfo := s.checkCVDConfirmation(ctx, symbol, tradeSide, log)
		if !cvdConfirmed {
			log.Warn().
				Str("trade_side", tradeSide).
				Str("cvd_direction", cvdInfo).
				Msg("❌ CVD confirmation failed - slope not in trade direction, skipping trade")
			return
		}
		log.Info().
			Str("trade_side", tradeSide).
			Str("cvd_direction", cvdInfo).
			Msg("✅ CVD confirmation passed - slope confirms trade direction")
	}

	// Execute the orderflow trade
	s.executeOrderflowTrade(ctx, symbol, watchlistData, currentPrice, watchlistData.Orderflow.StopLoss, tradeSide, log)
}

// Close closes the service resources.
func (s *Service) Close() error {
	return s.redis.Close()
}

// getCurrentSession returns the current active session name based on UTC time.
// Returns empty string if no session is active.
func (s *Service) getCurrentSession() string {
	now := time.Now().UTC()
	currentHour := now.Hour()

	for _, session := range s.config.SessionDefinitions {
		if !session.Enabled {
			continue
		}

		// Handle sessions that cross midnight (e.g., NY 13:00-21:00 doesn't, but some might)
		if session.StartHour <= session.EndHour {
			// Normal session (doesn't cross midnight)
			if currentHour >= session.StartHour && currentHour < session.EndHour {
				return session.Name
			}
		} else {
			// Session crosses midnight (e.g., 22:00 - 06:00)
			if currentHour >= session.StartHour || currentHour < session.EndHour {
				return session.Name
			}
		}
	}

	return ""
}

// isSignalForCurrentSession checks if the signal's VP session matches the current trading session.
// The signal's MarketStructure field contains the session name (e.g., "Asia_VAH", "London_VAL").
func (s *Service) isSignalForCurrentSession(marketStructure string) bool {
	currentSession := s.getCurrentSession()
	if currentSession == "" {
		return false
	}

	// MarketStructure format: "SessionName_Level" (e.g., "Asia_VAH", "London_VAL", "NY_POC")
	// Or just the level for non-session VP (e.g., "VAH", "VAL")
	// Check if the market structure starts with the current session name
	return strings.HasPrefix(marketStructure, currentSession+"_")
}

// calculatePositionSize calculates position size based on account equity and risk management.
// This implements professional risk management: position size is determined by max risk per trade.
//
// Formula:
//   - Risk Amount = Account Equity × Max Risk Per Trade %
//   - Position Size (in base currency) = Risk Amount / (SL Distance % × Entry Price)
//   - Position Size (in USDT) = Position Size × Entry Price
//
// Example with 1% max risk:
//   - Account Equity: $10,000
//   - Max Risk: 1% = $100
//   - Entry: $50,000, SL: $49,000 (2% SL distance)
//   - Position Size = $100 / (0.02 × $50,000) = $100 / $1,000 = 0.1 BTC
//   - Position Value = 0.1 × $50,000 = $5,000 USDT
func (s *Service) calculatePositionSize(ctx context.Context, entry, slDistance float64, log *logger.Logger) (float64, error) {
	// Get account equity from cross margin details
	accountDetails, err := s.api.GetCrossMarginDetails(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to get account details: %w", err)
	}

	// Extract base account equity from the map
	baseEquity := 0.0
	if equity, ok := accountDetails["total_account_equity"]; ok {
		switch v := equity.(type) {
		case float64:
			baseEquity = v
		case int:
			baseEquity = float64(v)
		case int64:
			baseEquity = float64(v)
		}
	}

	if baseEquity <= 0 {
		return 0, fmt.Errorf("invalid account equity: %.2f", baseEquity)
	}

	// Calculate unrealized PnL from open positions using live ticker prices
	// This matches how the frontend calculates total equity
	unrealizedPnL := 0.0
	positions, err := s.api.GetOpenPositions(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to fetch open positions for PnL calculation, using base equity only")
	} else if len(positions) > 0 {
		// Fetch live ticker prices for accurate PnL calculation
		tickerPrices, tickerErr := s.api.GetAllTickers(ctx)
		if tickerErr != nil {
			log.Warn().Err(tickerErr).Msg("Failed to fetch ticker prices, using mark_price from positions")
		}

		for _, pos := range positions {
			// Get position details
			activePos := 0.0
			if v, ok := pos["active_pos"].(float64); ok {
				activePos = v
			}
			if activePos == 0 {
				continue
			}

			entryPrice := 0.0
			if v, ok := pos["avg_price"].(float64); ok {
				entryPrice = v
			}

			// Get symbol from pair (e.g., "B-ETHFI_USDT" -> "ETHFIUSDT")
			pair := ""
			if v, ok := pos["pair"].(string); ok {
				pair = v
			}
			symbol := s.api.ConvertPairToSymbol(pair)

			// Get current price: prefer ticker price, fallback to mark_price
			currentPrice := 0.0
			if tickerPrices != nil {
				if price, ok := tickerPrices[symbol]; ok && price > 0 {
					currentPrice = price
				}
			}
			if currentPrice == 0 {
				if v, ok := pos["mark_price"].(float64); ok {
					currentPrice = v
				}
			}

			if entryPrice > 0 && currentPrice > 0 {
				size := math.Abs(activePos)
				var pnl float64
				if activePos > 0 {
					pnl = (currentPrice - entryPrice) * size
				} else {
					pnl = (entryPrice - currentPrice) * size
				}
				unrealizedPnL += pnl

				log.Debug().
					Str("symbol", symbol).
					Float64("active_pos", activePos).
					Float64("entry_price", entryPrice).
					Float64("current_price", currentPrice).
					Float64("pnl", pnl).
					Msg("Position PnL calculated")
			}
		}
	}

	// Total account equity = base equity + unrealized PnL
	accountEquity := baseEquity + unrealizedPnL

	log.Info().
		Float64("base_equity", baseEquity).
		Float64("unrealized_pnl", unrealizedPnL).
		Float64("total_equity", accountEquity).
		Msg("📊 Account equity calculated with unrealized PnL")

	// Get max risk percentage (default 1%)
	maxRiskPct := s.config.MaxRiskPerTradePct
	if maxRiskPct <= 0 {
		maxRiskPct = 1.0
	}

	// Calculate SL distance as percentage of entry price
	slDistancePct := (slDistance / entry) * 100.0

	// Position sizing formula:
	// - If SL distance <= maxRiskPct: Use full account equity
	// - If SL distance > maxRiskPct: Scale down proportionally
	//
	// Formula: Position Size (USDT) = Account Equity × min(1, maxRiskPct / slDistancePct)
	//
	// Examples (with maxRiskPct = 1%):
	// - SL 0.5% → scaleFactor = min(1, 1/0.5) = min(1, 2) = 1 → 100% of equity
	// - SL 1.0% → scaleFactor = min(1, 1/1.0) = min(1, 1) = 1 → 100% of equity
	// - SL 2.0% → scaleFactor = min(1, 1/2.0) = min(1, 0.5) = 0.5 → 50% of equity
	// - SL 5.0% → scaleFactor = min(1, 1/5.0) = min(1, 0.2) = 0.2 → 20% of equity

	scaleFactor := 1.0
	if slDistancePct > maxRiskPct {
		scaleFactor = maxRiskPct / slDistancePct
	}

	// Position size in USDT (before margin cap)
	positionSizeUSDT := accountEquity * scaleFactor

	// Cap position size to configured percentage of equity to leave room for fees and margin
	// This prevents "Insufficient funds" errors
	maxPositionPct := s.config.MaxPositionPct
	if maxPositionPct <= 0 {
		maxPositionPct = 0.95 // Default to 95%
	}
	maxPositionUSDT := accountEquity * maxPositionPct
	if positionSizeUSDT > maxPositionUSDT {
		log.Debug().
			Float64("original_position_usdt", positionSizeUSDT).
			Float64("max_position_usdt", maxPositionUSDT).
			Float64("max_position_pct", maxPositionPct*100).
			Msg("Position size capped to max position %")
		positionSizeUSDT = maxPositionUSDT
	}

	// Convert to base currency (e.g., BTC, ETH)
	positionSizeBase := positionSizeUSDT / entry

	log.Info().
		Float64("account_equity", accountEquity).
		Float64("max_risk_pct", maxRiskPct).
		Float64("sl_distance_pct", slDistancePct).
		Float64("scale_factor", scaleFactor).
		Float64("position_size_usdt", positionSizeUSDT).
		Float64("position_size_base", positionSizeBase).
		Float64("entry_price", entry).
		Msg("💰 Position size calculated (risk-based)")

	return positionSizeBase, nil
}

// checkCVDConfirmation checks if CVD confirms the trade direction.
// Uses a consistent lookback period (same as orderflow service) to ensure
// CVD reflects actual market conditions, not session-reset values.
// Returns (confirmed, direction_info_string).
func (s *Service) checkCVDConfirmation(ctx context.Context, symbol string, tradeSide string, log *logger.Logger) (bool, string) {
	// Parse CVD timeframe
	timeframe := 15 * time.Minute // default
	switch s.config.CVDTimeframe {
	case "1m":
		timeframe = time.Minute
	case "3m":
		timeframe = 3 * time.Minute
	case "5m":
		timeframe = 5 * time.Minute
	case "15m":
		timeframe = 15 * time.Minute
	case "30m":
		timeframe = 30 * time.Minute
	case "1h":
		timeframe = time.Hour
	}

	// Use consistent lookback (same as orderflow service) - NOT session-based
	// Session-based CVD resets at session start which gives misleading readings
	// when there was significant selling/buying pressure before the session
	candleCount := 50 // Match orderflow service lookback
	if s.config.CVDLookbackCandles > 0 {
		candleCount = s.config.CVDLookbackCandles + 5
	}
	if candleCount < 10 {
		candleCount = 10
	}

	cvdResult, err := s.cvdCalculator.CalculateFromProvider(ctx, symbol, timeframe, candleCount, time.Now())

	if err != nil {
		log.Warn().Err(err).Msg("Failed to fetch CVD data for confirmation")
		return false, "error_fetching" // Block trade when CVD fetch fails
	}

	if cvdResult == nil || len(cvdResult.Points) < 2 {
		log.Warn().Msg("Insufficient CVD data for confirmation")
		return false, "insufficient_data" // Block trade when CVD data is insufficient
	}

	// Check confirmation based on trade direction
	confirmation := cvd.CheckConfirmation(cvdResult, tradeSide, s.config.CVDLookbackCandles)

	log.Debug().
		Str("symbol", symbol).
		Str("trade_side", tradeSide).
		Float64("cvd_slope", confirmation.Slope).
		Str("cvd_direction", confirmation.Direction).
		Int("lookback", confirmation.LookbackUsed).
		Float64("start_cvd", confirmation.StartCVD).
		Float64("end_cvd", confirmation.EndCVD).
		Bool("confirmed", confirmation.IsValid).
		Int("candle_count", candleCount).
		Msg("📊 CVD confirmation check")

	return confirmation.IsValid, fmt.Sprintf("%s (slope: %.2f)", confirmation.Direction, confirmation.Slope)
}

// executeOrderflowTrade executes a trade based on orderflow signals.
// SL is placed at the opposite VP level (VAL for LONG, VAH for SHORT).
// TP is calculated as 2.5x the risk (SL distance).
func (s *Service) executeOrderflowTrade(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, currentPrice, stopLoss float64, tradeSide string, log *logger.Logger) {
	// Get VP levels from Redis for SL placement
	var vah, val float64
	key := s.redis.BuildKey("structurevp", symbol)
	if data, err := s.redis.Get(ctx, key); err == nil && data != "" {
		var vpCollection models.StructureVPCollection
		if err := json.Unmarshal([]byte(data), &vpCollection); err == nil && len(vpCollection.Structures) > 0 {
			// Find the most recent structure (should be the current session's VP)
			latestStructure := vpCollection.Structures[0]
			for _, st := range vpCollection.Structures {
				if st.EndTime > latestStructure.EndTime {
					latestStructure = st
				}
			}
			vah = latestStructure.VAH
			val = latestStructure.VAL
			log.Debug().
				Float64("vah", vah).
				Float64("val", val).
				Float64("poc", latestStructure.POC).
				Str("session", latestStructure.SessionName).
				Msg("📊 VP levels loaded for SL/TP calculation")
		}
	}

	// Calculate SL and TP based on VP levels
	var takeProfit float64
	var slPct float64
	rrMultiplier := 2.5 // Risk:Reward ratio

	if tradeSide == models.TradeSideLong {
		// LONG: SL at VAL, TP = 2.5x risk
		if val > 0 && val < currentPrice {
			stopLoss = val
			slDistance := currentPrice - stopLoss
			slPct = slDistance / currentPrice
			takeProfit = currentPrice + (slDistance * rrMultiplier)
			log.Info().
				Float64("entry", currentPrice).
				Float64("sl", stopLoss).
				Float64("sl_pct", slPct*100).
				Float64("tp", takeProfit).
				Float64("tp_pct", ((takeProfit-currentPrice)/currentPrice)*100).
				Float64("rr", rrMultiplier).
				Str("sl_level", "VAL").
				Msg("📊 Trade levels calculated (VP-based)")
		} else {
			// Fallback to percentage-based SL if VAL not available or invalid
			slPct = s.config.SLPercent / 100.0
			if slPct <= 0 {
				slPct = 0.015 // 1.5% default
			}
			stopLoss = currentPrice * (1 - slPct)
			takeProfit = currentPrice * (1 + slPct*rrMultiplier)
			log.Warn().
				Float64("entry", currentPrice).
				Float64("sl", stopLoss).
				Float64("sl_pct", slPct*100).
				Float64("tp", takeProfit).
				Float64("val", val).
				Msg("📊 Trade levels calculated (fallback %-based, VAL invalid)")
		}
		s.executeTrade(ctx, symbol, watchlistData, currentPrice, stopLoss, takeProfit, tradeSide, slPct, log)
	} else {
		// SHORT: SL at VAH, TP = 2.5x risk
		if vah > 0 && vah > currentPrice {
			stopLoss = vah
			slDistance := stopLoss - currentPrice
			slPct = slDistance / currentPrice
			takeProfit = currentPrice - (slDistance * rrMultiplier)
			log.Info().
				Float64("entry", currentPrice).
				Float64("sl", stopLoss).
				Float64("sl_pct", slPct*100).
				Float64("tp", takeProfit).
				Float64("tp_pct", ((currentPrice-takeProfit)/currentPrice)*100).
				Float64("rr", rrMultiplier).
				Str("sl_level", "VAH").
				Msg("📊 Trade levels calculated (VP-based)")
		} else {
			// Fallback to percentage-based SL if VAH not available or invalid
			slPct = s.config.SLPercent / 100.0
			if slPct <= 0 {
				slPct = 0.015 // 1.5% default
			}
			stopLoss = currentPrice * (1 + slPct)
			takeProfit = currentPrice * (1 - slPct*rrMultiplier)
			log.Warn().
				Float64("entry", currentPrice).
				Float64("sl", stopLoss).
				Float64("sl_pct", slPct*100).
				Float64("tp", takeProfit).
				Float64("vah", vah).
				Msg("📊 Trade levels calculated (fallback %-based, VAH invalid)")
		}
		s.executeTrade(ctx, symbol, watchlistData, currentPrice, stopLoss, takeProfit, tradeSide, slPct, log)
	}
}

// executeTrade executes the actual trade with calculated SL/TP.
func (s *Service) executeTrade(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, currentPrice, stopLoss, takeProfit float64, tradeSide string, slPct float64, log *logger.Logger) {
	slDistance := currentPrice * slPct
	slDistancePct := slPct * 100

	// Calculate position size
	quantity, err := s.calculatePositionSize(ctx, currentPrice, slDistance, log)
	if err != nil || quantity <= 0 {
		log.Warn().Err(err).Msg("Invalid position size, skipping trade")
		return
	}

	// Check if execution is enabled
	if !s.config.ExecutionEnabled {
		log.Info().
			Str("direction", tradeSide).
			Float64("entry", currentPrice).
			Float64("sl", stopLoss).
			Float64("sl_pct", slDistancePct).
			Float64("tp", takeProfit).
			Float64("quantity", quantity).
			Msg("🔄 DRY RUN: Would place orderflow trade")
		return
	}

	// Convert direction to side for API
	side := "buy"
	if tradeSide == models.TradeSideShort || tradeSide == models.DirectionBearish {
		side = "sell"
	}

	// Execute order
	price := 0.0
	if s.config.OrderType != "market" {
		price = currentPrice
	}
	orderResp, err := s.api.PlaceOrder(ctx, symbol, price, side, s.config.OrderType, quantity, stopLoss, takeProfit, s.config.Leverage)
	if err != nil {
		log.Error().Err(err).Msg("Failed to execute orderflow trade")
		return
	}

	pair := s.api.ConvertSymbolToPair(symbol)
	orderID := orderResp.GetOrderID()

	// Save trade to Redis
	entryZoneType := models.EntryZoneTypeOrderflow
	s.saveTradeToRedis(ctx, pair, symbol, orderID, tradeSide, currentPrice, stopLoss, takeProfit, slDistancePct, quantity, entryZoneType, "orderflow", log)

	log.Info().
		Str("order_id", orderID).
		Str("side", tradeSide).
		Float64("entry", currentPrice).
		Float64("sl", stopLoss).
		Float64("tp", takeProfit).
		Float64("quantity", quantity).
		Msg("✅ Orderflow trade executed successfully")

	// Send Telegram notification AFTER order is placed (for minimal latency on order execution)
	if s.notificationService != nil {
		// Calculate TP distance percentage correctly for both long and short
		var tpDistancePct float64
		var rrRatio float64
		if tradeSide == models.TradeSideLong {
			tpDistancePct = (takeProfit - currentPrice) / currentPrice * 100
			rrRatio = (takeProfit - currentPrice) / (currentPrice - stopLoss)
		} else {
			tpDistancePct = (currentPrice - takeProfit) / currentPrice * 100
			rrRatio = (currentPrice - takeProfit) / (stopLoss - currentPrice)
		}

		// Calculate risk amount
		riskAmountUSDT := currentPrice * quantity * slDistancePct / 100
		potentialProfit := currentPrice * quantity * tpDistancePct / 100

		notification := models.TradeNotification{
			Symbol:          symbol,
			Exchange:        s.exchangeName,
			Timestamp:       time.Now(),
			TradeID:         orderID,
			Side:            tradeSide,
			OrderType:       s.config.OrderType,
			EntryPrice:      currentPrice,
			StopLoss:        stopLoss,
			TakeProfit:      takeProfit,
			CurrentPrice:    currentPrice,
			Quantity:        quantity,
			AmountUSDT:      currentPrice * quantity,
			Leverage:        s.config.Leverage,
			SLDistancePct:   slDistancePct,
			TPDistancePct:   tpDistancePct,
			RiskRewardRatio: rrRatio,
			RiskAmountUSDT:  riskAmountUSDT,
			PotentialProfit: potentialProfit,
			MarketStructure: watchlistData.MarketStructure,
		}

		// Add all orderflow data if available
		if watchlistData.Orderflow != nil {
			notification.Signals = watchlistData.Orderflow.Signals
			notification.OrderflowScore = watchlistData.Orderflow.Score
			notification.BuyVolume = watchlistData.Orderflow.BuyVolume
			notification.SellVolume = watchlistData.Orderflow.SellVolume
			notification.Delta = watchlistData.Orderflow.Delta
			notification.ImbalanceCount = watchlistData.Orderflow.ImbalanceCount
			notification.ImbalanceRatio = watchlistData.Orderflow.ImbalanceRatio
			notification.AbsorptionLevel = watchlistData.Orderflow.AbsorptionLevel
			notification.VPLevelType = watchlistData.Orderflow.VPLevelType
			notification.Confirmation = watchlistData.Orderflow.Confirmation
		}

		// Add zone info
		if watchlistData.Zone.Low > 0 || watchlistData.Zone.High > 0 {
			notification.POIZoneLow = watchlistData.Zone.Low
			notification.POIZoneHigh = watchlistData.Zone.High
		}

		// Send notification in background to not block
		go func() {
			if err := s.notificationService.NotifyTradeExecution(ctx, notification); err != nil {
				log.Warn().Err(err).Msg("Failed to send trade notification")
			}
		}()
	}
}

func (s *Service) isTradeCooldownActive(ctx context.Context, symbol string) (bool, error) {
	key := s.redis.BuildKey("watcher_cooldown", symbol)
	return s.redis.Exists(ctx, key)
}

// saveTradeToRedis saves trade data to Redis for trailing SL calculations.
// Keyed by pair - upserts (replaces) existing data for the same pair.
// No TTL - data persists until replaced by a new trade on the same pair.
func (s *Service) saveTradeToRedis(ctx context.Context, pair, symbol, orderID, direction string, entry, sl, tp, slDistancePct, quantity float64, entryZoneType, confirmationType string, log *logger.Logger) {
	trade := models.Trade{
		Pair:                  pair,
		Symbol:                symbol,
		Exchange:              s.exchangeName,
		OrderID:               orderID,
		Side:                  direction,
		Direction:             direction,
		Entry:                 entry,
		Quantity:              quantity,
		OriginalSL:            sl,
		OriginalTP:            tp,
		OriginalSLDistancePct: slDistancePct,
		EntryZoneType:         entryZoneType,
		ConfirmationType:      confirmationType,
		CreatedAt:             time.Now().UTC(),
	}

	data, err := json.Marshal(trade)
	if err != nil {
		log.Warn().Err(err).Str("pair", pair).Msg("⚠️ Failed to marshal trade data")
		return
	}

	// Store with no TTL (0 = no expiration)
	key := s.redis.BuildKey("trade", pair)
	if err := s.redis.Set(ctx, key, string(data), 0); err != nil {
		log.Warn().Err(err).Str("pair", pair).Msg("⚠️ Failed to save trade to Redis")
		return
	}

	log.Info().
		Str("pair", pair).
		Str("order_id", orderID).
		Float64("entry", entry).
		Float64("original_sl", sl).
		Float64("sl_distance_pct", slDistancePct).
		Msg("💾 Trade saved to Redis")
}
