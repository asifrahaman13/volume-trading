// Package interfaces defines contracts for exchange APIs, repositories, and services.
// All service implementations must satisfy these interfaces to ensure testability,
// dependency injection, and clean architecture.
package interfaces

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// =============================================================================
// Volume Profile Service Interface
// =============================================================================

// VolumeProfileService defines the contract for volume profile analysis service.
type VolumeProfileService interface {
	// Run runs the volume profile service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// GetStructureVP retrieves structure-based VP data for a symbol.
	GetStructureVP(ctx context.Context, symbol string) (*models.StructureVPCollection, error)
}

// =============================================================================
// Watchlist Service Interface
// =============================================================================

// WatchlistService defines the contract for watchlist service.
type WatchlistService interface {
	// Run runs the watchlist service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// RunAnalysisCycle runs one complete analysis cycle for all symbols.
	RunAnalysisCycle(ctx context.Context) error

	// Close closes all connections.
	Close() error
}

// =============================================================================
// Execution Service Interface
// =============================================================================

// ExecutionService defines the contract for execution service.
type ExecutionService interface {
	// Run runs the execution service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// Close closes all connections.
	Close() error

	// SetNotificationService sets the notification service for trade alerts.
	SetNotificationService(ns NotificationService)
}

// =============================================================================
// Orderflow Service Interface
// =============================================================================

// OrderflowService defines the contract for orderflow monitoring service.
type OrderflowService interface {
	// Run runs the orderflow service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// Close closes all connections.
	Close() error
}

// =============================================================================
// Order Manager Service Interface
// =============================================================================

// OrderManagerService defines the contract for order manager service.
type OrderManagerService interface {
	// Run runs the order manager service continuously.
	Run(ctx context.Context) error

	// RunCycle runs a single order management cycle.
	RunCycle(ctx context.Context)

	// Close closes all connections.
	Close() error
}

// =============================================================================
// Notification Service Interface
// =============================================================================

// NotificationService defines the contract for trade notifications.
type NotificationService interface {
	// Start initializes the notification service.
	Start(ctx context.Context) error

	// Stop shuts down the notification service.
	Stop() error

	// NotifyTradeExecution sends a notification for a trade execution.
	NotifyTradeExecution(ctx context.Context, trade models.TradeNotification) error

	// IsEnabled returns whether notifications are enabled.
	IsEnabled() bool
}

// =============================================================================
// CVD Calculator Interface
// =============================================================================

// CVDCalculator defines the contract for CVD calculation.
type CVDCalculator interface {
	// Calculate computes CVD from footprint candles.
	Calculate(candles []models.FootprintCandle) *models.CVDResult

	// CalculateFromProvider fetches footprint candles and calculates CVD.
	CalculateFromProvider(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) (*models.CVDResult, error)

	// CalculateFromTime calculates CVD starting from a specific time.
	CalculateFromTime(ctx context.Context, symbol string, timeframe time.Duration, startTime time.Time) (*models.CVDResult, error)
}

// =============================================================================
// Order Block Detector Interface
// =============================================================================

// OrderBlockDetector defines the contract for Order Block detection.
type OrderBlockDetector interface {
	// DetectOrderBlocks finds all Order Blocks in the candle data for the given direction.
	DetectOrderBlocks(candles models.CandleSlice, direction string) []models.OrderBlockResult

	// DetectAllOrderBlocks finds Order Blocks in both directions.
	DetectAllOrderBlocks(candles models.CandleSlice) []models.OrderBlockResult
}

// =============================================================================
// Trailing SL Calculator Interface
// =============================================================================

// TrailingSLCalculator defines the contract for trade management calculations.
type TrailingSLCalculator interface {
	// CalculateTrailingSL checks for max TP payout and breakeven conditions.
	CalculateTrailingSL(
		ctx context.Context,
		pair string,
		symbol string,
		side string,
		avgPrice float64,
		currentPrice float64,
		currentSL float64,
		currentTP float64,
	) (newSL float64, profitMultiple float64, shouldUpdate bool, updateType string, err error)
}

// =============================================================================
// Position Size Calculator Interface
// =============================================================================

// PositionSizeCalculator defines the contract for position sizing.
type PositionSizeCalculator interface {
	// CalculatePositionSize calculates position size based on risk management rules.
	CalculatePositionSize(ctx context.Context, entry, slDistance float64) (float64, error)
}

// =============================================================================
// Trade Cooldown Checker Interface
// =============================================================================

// TradeCooldownChecker defines the contract for trade cooldown management.
type TradeCooldownChecker interface {
	// IsCooldownActive checks if a symbol is in cooldown period.
	IsCooldownActive(ctx context.Context, symbol string) (bool, error)

	// SetCooldown sets a cooldown for a symbol.
	SetCooldown(ctx context.Context, symbol string, duration time.Duration) error
}

// =============================================================================
// VP Level Analyzer Interface
// =============================================================================

// VPLevelAnalyzer defines the contract for VP level analysis.
type VPLevelAnalyzer interface {
	// IsPriceAtKeyLevel checks if price is at a key VP level.
	IsPriceAtKeyLevel(vp *models.VolumeProfileCacheData, currentPrice float64) bool

	// GetKeyLevelType returns the type of key level (POC, VAH, VAL, etc.).
	GetKeyLevelType(vp *models.VolumeProfileCacheData, currentPrice float64) string

	// GetKeyLevelPrice returns the price of the key level.
	GetKeyLevelPrice(vp *models.VolumeProfileCacheData, levelType string) float64
}

// =============================================================================
// Stop Loss Calculator Interface
// =============================================================================

// StopLossCalculator defines the contract for stop loss calculation.
type StopLossCalculator interface {
	// CalculateStopLoss calculates stop loss based on candles and direction.
	CalculateStopLoss(candles models.CandleSlice, direction string, currentPrice float64) float64

	// CalculateStopLossFromCandles calculates stop loss from candle data.
	CalculateStopLossFromCandles(candles models.CandleSlice, direction models.TradeDirection, currentPrice float64) float64
}

// =============================================================================
// Signal Publisher Interface
// =============================================================================

// SignalPublisher defines the contract for publishing trade signals.
type SignalPublisher interface {
	// PublishTrade publishes a trade signal to Redis.
	PublishTrade(ctx context.Context, symbol string, trade *models.WatchlistCacheData, signals []string, score float64) error

	// PublishSymbolsForOrderflow publishes symbols for orderflow monitoring.
	PublishSymbolsForOrderflow(ctx context.Context, symbols map[string]string) error
}

// =============================================================================
// Trade Executor Interface
// =============================================================================

// TradeExecutor defines the contract for trade execution.
type TradeExecutor interface {
	// ExecuteTrade executes a trade with the given parameters.
	ExecuteTrade(
		ctx context.Context,
		symbol string,
		watchlistData *models.WatchlistCacheData,
		currentPrice, stopLoss, takeProfit float64,
		tradeSide string,
		slPct float64,
	) error
}

// =============================================================================
// Chart Generator Interface
// =============================================================================

// ChartGenerator defines the contract for chart screenshot generation.
type ChartGenerator interface {
	// GenerateCharts generates chart screenshots for a trade.
	GenerateCharts(ctx context.Context, trade models.TradeNotification) []models.ChartScreenshot
}

// =============================================================================
// Message Formatter Interface
// =============================================================================

// MessageFormatter defines the contract for formatting trade messages.
type MessageFormatter interface {
	// FormatTradeMessage formats a trade notification into a message string.
	FormatTradeMessage(trade models.TradeNotification) string
}

// =============================================================================
// Consolidation Finder Interface
// =============================================================================

// ConsolidationFinder defines the contract for finding consolidation zones.
type ConsolidationFinder interface {
	// FindConsolidationStart finds the start of a consolidation zone.
	FindConsolidationStart(candles models.CandleSlice, obIdx int) int
}

// =============================================================================
// POC Calculator Interface
// =============================================================================

// POCCalculator defines the contract for POC calculation.
type POCCalculator interface {
	// CalculatePOC calculates the Point of Control from candles.
	CalculatePOC(candles models.CandleSlice) float64
}
