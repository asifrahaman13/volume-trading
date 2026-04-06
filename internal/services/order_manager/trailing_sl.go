package order_manager

import (
	"context"
	"encoding/json"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// TrailingSLCalculator handles max TP payout logic.
// Note: Breakeven removed. CHOCH exit handles trade management with activation threshold from tiers.
type TrailingSLCalculator struct {
	cfg   config.TrailingStopLossConfig
	api   interfaces.ExchangeAPI
	redis *repository.RedisRepository
	log   *logger.Logger
}

// MaxTPResult contains the result of max TP payout check.
type MaxTPResult struct {
	UpdateType string
}

// Compile-time interface verification
var _ interfaces.TrailingSLCalculator = (*TrailingSLCalculator)(nil)

// NewTrailingSLCalculator creates a new trailing SL calculator.
func NewTrailingSLCalculator(
	cfg config.TrailingStopLossConfig,
	api interfaces.ExchangeAPI,
	redis *repository.RedisRepository,
	log *logger.Logger,
) *TrailingSLCalculator {
	return &TrailingSLCalculator{
		cfg:   cfg,
		api:   api,
		redis: redis,
		log:   log,
	}
}

// CheckMaxTPPayout checks if position should be closed to book profit.
// max_tp_payout is now a raw percentage (e.g., 2.5 means close at 2.5% profit)
// Returns: profitPct, result (nil if no action needed)
func (c *TrailingSLCalculator) CheckMaxTPPayout(
	ctx context.Context,
	pair string,
	symbol string,
	side string,
	avgPrice float64,
	currentPrice float64,
	currentSL float64,
) (profitPct float64, result *MaxTPResult) {
	// Try to get original SL distance from Redis by pair
	var slDistancePct float64

	trade := c.GetOriginalTrade(ctx, pair)
	if trade != nil && trade.OriginalSLDistancePct > 0 {
		slDistancePct = trade.OriginalSLDistancePct
		c.log.Debug().
			Str("symbol", symbol).
			Str("pair", pair).
			Float64("original_sl_distance_pct", slDistancePct).
			Msg("Using original SL distance from Redis")
	} else {
		// Fallback: calculate from current SL
		slDistance := c.calculateSLDistance(side, avgPrice, currentSL)
		if slDistance <= 0 {
			c.log.Debug().
				Str("symbol", symbol).
				Float64("avg_price", avgPrice).
				Float64("current_sl", currentSL).
				Msg("Invalid SL distance, cannot calculate profit")
			return 0, nil
		}
		slDistancePct = slDistance * 100
	}

	// Get the appropriate tier based on original SL distance
	tier := c.cfg.GetTierForSLDistance(slDistancePct)
	if tier == nil {
		c.log.Debug().
			Str("symbol", symbol).
			Float64("sl_distance_pct", slDistancePct).
			Msg("No matching SL tier found")
		return 0, nil
	}

	// Calculate profit percentage directly
	profitDistance := c.calculateProfitDistance(side, avgPrice, currentPrice)
	profitPct = profitDistance * 100 // Convert to percentage

	maxTPPayout := tier.MaxTPPayout // Now this is raw percentage (e.g., 2.5 = 2.5%)

	c.log.Debug().
		Str("symbol", symbol).
		Float64("sl_distance_pct", slDistancePct).
		Float64("tier_max_sl", tier.MaxSLDistancePct).
		Float64("max_tp_payout_pct", maxTPPayout).
		Float64("profit_pct", profitPct).
		Msg("Checking max TP payout")

	// Check if we should close position to book profit (max_tp_payout is now raw %)
	if maxTPPayout > 0 && profitPct >= maxTPPayout {
		c.log.Info().
			Str("symbol", symbol).
			Float64("profit_pct", profitPct).
			Float64("max_tp_payout_pct", maxTPPayout).
			Float64("entry_price", avgPrice).
			Float64("current_price", currentPrice).
			Msg("💰 Max TP payout reached - closing position to book profit")
		return profitPct, &MaxTPResult{
			UpdateType: models.TSLUpdateTypeClosePosition,
		}
	}

	return profitPct, nil
}

// CalculateTrailingSL is kept for interface compatibility but now only handles max TP payout.
// The actual trailing is done by CHOCH exit strategy.
func (c *TrailingSLCalculator) CalculateTrailingSL(
	ctx context.Context,
	pair string,
	symbol string,
	side string,
	avgPrice float64,
	currentPrice float64,
	currentSL float64,
	currentTP float64,
) (newSL float64, profitMultiple float64, shouldUpdate bool, updateType string, err error) {
	profitMultiple, result := c.CheckMaxTPPayout(ctx, pair, symbol, side, avgPrice, currentPrice, currentSL)
	if result != nil {
		return 0, profitMultiple, true, result.UpdateType, nil
	}
	return 0, profitMultiple, false, "", nil
}

// calculateSLDistance calculates the SL distance as a ratio of entry price.
func (c *TrailingSLCalculator) calculateSLDistance(
	side string,
	avgPrice float64,
	currentSL float64,
) float64 {
	if currentSL <= 0 || avgPrice <= 0 {
		return 0
	}

	if side == models.OrderSideBuy || side == models.TradeSideLong {
		if currentSL < avgPrice {
			return (avgPrice - currentSL) / avgPrice
		}
	} else {
		if currentSL > avgPrice {
			return (currentSL - avgPrice) / avgPrice
		}
	}
	return 0
}

// calculateProfitDistance calculates the profit distance as a ratio of entry price.
func (c *TrailingSLCalculator) calculateProfitDistance(
	side string,
	avgPrice float64,
	currentPrice float64,
) float64 {
	if avgPrice <= 0 {
		return 0
	}

	if side == models.OrderSideBuy || side == models.TradeSideLong {
		return (currentPrice - avgPrice) / avgPrice
	}
	return (avgPrice - currentPrice) / avgPrice
}

// GetOriginalTrade fetches the original trade data from Redis by pair.
func (c *TrailingSLCalculator) GetOriginalTrade(ctx context.Context, pair string) *models.Trade {
	if c.redis == nil {
		return nil
	}

	key := c.redis.BuildKey("trade", pair)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var trade models.Trade
	if err := json.Unmarshal([]byte(data), &trade); err != nil {
		c.log.Debug().
			Err(err).
			Str("pair", pair).
			Msg("Failed to decode trade from Redis")
		return nil
	}

	return &trade
}
