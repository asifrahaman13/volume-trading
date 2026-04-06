// Package common provides shared utilities for all services.
package common

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
)

// PositionLimitChecker provides position limit checking functionality.
type PositionLimitChecker struct {
	api              interfaces.AccountOperations
	maxOpenPositions int
	logger           *logger.Logger
}

// NewPositionLimitChecker creates a new position limit checker.
// Pass maxOpenPositions = 0 to disable the limit check.
func NewPositionLimitChecker(api interfaces.AccountOperations, maxOpenPositions int, log *logger.Logger) *PositionLimitChecker {
	return &PositionLimitChecker{
		api:              api,
		maxOpenPositions: maxOpenPositions,
		logger:           log,
	}
}

// PositionLimitResult holds the result of a position limit check.
type PositionLimitResult struct {
	LimitReached     bool
	CurrentPositions int
	MaxPositions     int
}

// countActivePositions filters positions to count only those with non-zero active_pos.
// The API returns all positions, but only those with active_pos != 0 are actually open.
func countActivePositions(positions []map[string]interface{}) int {
	count := 0
	for _, pos := range positions {
		var activePos float64
		switch v := pos["active_pos"].(type) {
		case float64:
			activePos = v
		case int:
			activePos = float64(v)
		case int64:
			activePos = float64(v)
		}
		if activePos != 0 {
			count++
		}
	}
	return count
}

// CheckLimit checks if the max open positions limit has been reached.
// Returns PositionLimitResult with details about the check.
// If maxOpenPositions is 0, the check is skipped and LimitReached is false.
func (c *PositionLimitChecker) CheckLimit(ctx context.Context) (*PositionLimitResult, error) {
	result := &PositionLimitResult{
		MaxPositions: c.maxOpenPositions,
	}

	// Skip check if limit is disabled
	if c.maxOpenPositions <= 0 {
		return result, nil
	}

	positions, err := c.api.GetOpenPositions(ctx)
	if err != nil {
		return nil, err
	}

	// Count only positions with non-zero active_pos (actually open positions)
	result.CurrentPositions = countActivePositions(positions)
	result.LimitReached = result.CurrentPositions >= c.maxOpenPositions

	return result, nil
}

// ShouldSkipCycle checks if the cycle should be skipped due to position limit.
// Logs appropriate messages and sets span attributes.
// Returns true if the cycle should be skipped.
func (c *PositionLimitChecker) ShouldSkipCycle(ctx context.Context, span trace.Span) bool {
	if c.maxOpenPositions <= 0 {
		return false
	}

	result, err := c.CheckLimit(ctx)
	if err != nil {
		c.logger.Warn().Err(err).Msg("⚠️ Failed to check open positions count")
		return false // Continue on error
	}

	if span != nil {
		span.SetAttributes(attribute.Int("positions.current", result.CurrentPositions))
	}

	if result.LimitReached {
		c.logger.Info().
			Int("current_positions", result.CurrentPositions).
			Int("max_positions", result.MaxPositions).
			Msg("⏭️ Skipping cycle: max open positions limit reached")

		if span != nil {
			span.SetAttributes(
				attribute.Int("positions.max", result.MaxPositions),
				attribute.Bool("skipped.max_positions", true),
			)
		}
		return true
	}

	return false
}
