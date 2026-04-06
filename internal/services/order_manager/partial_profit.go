package order_manager

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// PartialProfitCalculator handles partial profit taking logic.
type PartialProfitCalculator struct {
	cfg   config.PartialProfitConfig
	api   interfaces.ExchangeAPI
	redis *repository.RedisRepository
	log   *logger.Logger
}

// NewPartialProfitCalculator creates a new partial profit calculator.
func NewPartialProfitCalculator(
	cfg config.PartialProfitConfig,
	api interfaces.ExchangeAPI,
	redis *repository.RedisRepository,
	log *logger.Logger,
) *PartialProfitCalculator {
	return &PartialProfitCalculator{
		cfg:   cfg,
		api:   api,
		redis: redis,
		log:   log,
	}
}

// CheckAndExecutePartialProfit checks if any partial profit tier should be executed.
// Returns true if a partial close was executed, along with the tier index and quantity closed.
func (c *PartialProfitCalculator) CheckAndExecutePartialProfit(
	ctx context.Context,
	job models.PositionJob,
	symbol string,
	currentPrice float64,
) (executed bool, tierIdx int, quantityClosed float64, err error) {
	if !c.cfg.Enabled || len(c.cfg.Tiers) == 0 {
		return false, -1, 0, nil
	}

	// Get current partial profit state from Redis
	state, err := c.getPartialProfitState(ctx, job.PositionID)
	if err != nil {
		c.log.Debug().Str("position_id", job.PositionID).Msg("No existing partial profit state, creating new")
		state = &models.PartialProfitState{
			PositionID:    job.PositionID,
			Symbol:        symbol,
			TiersExecuted: []int{},
			OriginalQty:   job.Quantity,
		}
	}

	// Calculate profit metrics using ORIGINAL SL from Redis (not current SL)
	var profitPct, rrMultiple float64
	var slDistancePct float64

	// Try to get original SL distance from Redis
	trade := c.getOriginalTrade(ctx, job.Pair)
	if trade != nil && trade.OriginalSLDistancePct > 0 {
		slDistancePct = trade.OriginalSLDistancePct
		c.log.Debug().
			Str("symbol", symbol).
			Float64("original_sl", trade.OriginalSL).
			Float64("original_sl_distance_pct", slDistancePct).
			Msg("Using original SL from Redis for partial profit")
	} else {
		// Fallback: calculate from current SL
		if job.Side == models.TradeSideLong {
			if job.CurrentSL > 0 && job.CurrentSL < job.AvgPrice {
				slDistancePct = (job.AvgPrice - job.CurrentSL) / job.AvgPrice * 100
			}
		} else {
			if job.CurrentSL > 0 && job.CurrentSL > job.AvgPrice {
				slDistancePct = (job.CurrentSL - job.AvgPrice) / job.AvgPrice * 100
			}
		}
		c.log.Debug().
			Str("symbol", symbol).
			Float64("current_sl", job.CurrentSL).
			Float64("sl_distance_pct", slDistancePct).
			Msg("No original SL in Redis, using current SL for partial profit")
	}

	// Calculate profit percentage and R:R multiple
	if job.Side == models.TradeSideLong {
		profitPct = (currentPrice - job.AvgPrice) / job.AvgPrice * 100
	} else {
		profitPct = (job.AvgPrice - currentPrice) / job.AvgPrice * 100
	}

	if slDistancePct > 0 {
		rrMultiple = profitPct / slDistancePct
	}

	c.log.Debug().
		Str("symbol", symbol).
		Str("position_id", job.PositionID).
		Float64("profit_pct", profitPct).
		Float64("sl_distance_pct", slDistancePct).
		Float64("rr_multiple", rrMultiple).
		Float64("quantity", job.Quantity).
		Float64("total_closed", state.TotalClosed).
		Ints("tiers_executed", state.TiersExecuted).
		Msg("Checking partial profit conditions")

	// Check each tier
	for tierIdx, tier := range c.cfg.Tiers {
		// Skip if this tier was already executed
		if c.tierExecuted(state, tierIdx) {
			continue
		}

		// Check tier conditions
		if profitPct < tier.MinProfitPct {
			continue
		}
		if rrMultiple < tier.MinRRMultiple {
			continue
		}

		// Calculate quantity to close
		remainingQty := job.Quantity - state.TotalClosed
		if remainingQty <= 0 {
			c.log.Debug().Str("symbol", symbol).Msg("No remaining quantity for partial close")
			return false, -1, 0, nil
		}

		quantityToClose := remainingQty * tier.ClosePercent

		c.log.Info().
			Str("symbol", symbol).
			Str("position_id", job.PositionID).
			Int("tier", tierIdx+1).
			Float64("profit_pct", profitPct).
			Float64("rr_multiple", rrMultiple).
			Float64("remaining_qty", remainingQty).
			Float64("close_percent", tier.ClosePercent).
			Float64("quantity_to_close", quantityToClose).
			Msg("💰 Executing partial profit")

		// Execute partial close
		err = c.api.PartialClosePosition(ctx, job.PositionID, symbol, job.Side, quantityToClose)
		if err != nil {
			c.log.Error().Err(err).Str("symbol", symbol).Msg("Failed to execute partial close")
			return false, tierIdx, 0, err
		}

		// Update state
		state.TiersExecuted = append(state.TiersExecuted, tierIdx)
		state.TotalClosed += quantityToClose
		state.LastUpdateTime = time.Now()

		// Save state to Redis
		if err := c.savePartialProfitState(ctx, state); err != nil {
			c.log.Warn().Err(err).Str("position_id", job.PositionID).Msg("Failed to save partial profit state")
		}

		c.log.Info().
			Str("symbol", symbol).
			Str("position_id", job.PositionID).
			Int("tier", tierIdx+1).
			Float64("quantity_closed", quantityToClose).
			Float64("total_closed", state.TotalClosed).
			Msg("✅ Partial profit executed successfully")

		return true, tierIdx, quantityToClose, nil
	}

	return false, -1, 0, nil
}

// getOriginalTrade fetches the original trade data from Redis by pair.
func (c *PartialProfitCalculator) getOriginalTrade(ctx context.Context, pair string) *models.Trade {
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

// tierExecuted checks if a tier has already been executed.
func (c *PartialProfitCalculator) tierExecuted(state *models.PartialProfitState, tierIdx int) bool {
	for _, executed := range state.TiersExecuted {
		if executed == tierIdx {
			return true
		}
	}
	return false
}

// getPartialProfitState retrieves partial profit state from Redis.
func (c *PartialProfitCalculator) getPartialProfitState(ctx context.Context, positionID string) (*models.PartialProfitState, error) {
	key := c.redis.BuildKey("partial_profit", positionID)
	data, err := c.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, fmt.Errorf("no state found")
	}

	var state models.PartialProfitState
	if err := json.Unmarshal([]byte(data), &state); err != nil {
		return nil, err
	}

	return &state, nil
}

// savePartialProfitState saves partial profit state to Redis.
func (c *PartialProfitCalculator) savePartialProfitState(ctx context.Context, state *models.PartialProfitState) error {
	key := c.redis.BuildKey("partial_profit", state.PositionID)
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}

	// Set with 7 day TTL (positions shouldn't last longer)
	return c.redis.Set(ctx, key, string(data), 7*24*time.Hour)
}
