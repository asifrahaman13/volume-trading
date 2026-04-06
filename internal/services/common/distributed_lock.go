// Package common provides shared utilities for all services.
package common

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/repository"
)

// AnalysisCycleLock provides a distributed lock for analysis services.
// Only one of direction, liquidation, or watchlist can run at a time.
type AnalysisCycleLock struct {
	redis       *repository.RedisRepository
	serviceName string
	lockKey     string
	lockTTL     time.Duration
	logger      *logger.Logger
}

const (
	lockModeNX = "NX"
)

// NewAnalysisCycleLock creates a new distributed lock for analysis cycle coordination.
// serviceName identifies which service is acquiring the lock (e.g., "direction", "liquidation", "watchlist").
// lockTTL is the maximum time the lock can be held (should be longer than the longest cycle).
func NewAnalysisCycleLock(redis *repository.RedisRepository, serviceName string, lockTTL time.Duration, log *logger.Logger) *AnalysisCycleLock {
	return &AnalysisCycleLock{
		redis:       redis,
		serviceName: serviceName,
		lockKey:     redis.BuildKey("analysis_cycle_lock"),
		lockTTL:     lockTTL,
		logger:      log,
	}
}

// TryAcquire attempts to acquire the distributed lock.
// Returns true if the lock was acquired, false if another service holds it.
// The lock automatically expires after lockTTL to prevent deadlocks.
func (l *AnalysisCycleLock) TryAcquire(ctx context.Context) (bool, error) {
	client := l.redis.GetClient()

	// Use SET with NX option (set if not exists) with expiration for atomic lock acquisition
	result, err := client.SetArgs(ctx, l.lockKey, l.serviceName, redis.SetArgs{
		Mode: lockModeNX,
		TTL:  l.lockTTL,
	}).Result()
	if err != nil && err != redis.Nil {
		l.logger.Error().Err(err).Str("service", l.serviceName).Msg("Failed to acquire analysis cycle lock")
		return false, err
	}

	// SetArgs with NX returns empty string if key already exists, non-empty ("OK") if set
	if result != "" {
		l.logger.Debug().
			Str("service", l.serviceName).
			Str("lock_key", l.lockKey).
			Dur("ttl", l.lockTTL).
			Msg("🔒 Acquired analysis cycle lock")
		return true, nil
	}

	// Lock is held by another service - check who holds it
	holder, err := client.Get(ctx, l.lockKey).Result()
	if err != nil && err != redis.Nil {
		l.logger.Warn().Err(err).Msg("Failed to check lock holder")
	} else if holder != "" {
		l.logger.Debug().
			Str("service", l.serviceName).
			Str("holder", holder).
			Msg("⏭️ Analysis cycle lock held by another service, skipping")
	}

	return false, nil
}

// Release releases the distributed lock.
// Only releases if this service is the current holder (prevents releasing another service's lock).
func (l *AnalysisCycleLock) Release(ctx context.Context) error {
	client := l.redis.GetClient()

	// Use Lua script for atomic check-and-delete
	// Only delete if we are the current holder
	script := redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("DEL", KEYS[1])
		else
			return 0
		end
	`)

	result, err := script.Run(ctx, client, []string{l.lockKey}, l.serviceName).Int64()
	if err != nil {
		l.logger.Error().Err(err).Str("service", l.serviceName).Msg("Failed to release analysis cycle lock")
		return err
	}

	if result == 1 {
		l.logger.Debug().
			Str("service", l.serviceName).
			Msg("🔓 Released analysis cycle lock")
	}

	return nil
}

// WithLock executes the given function while holding the distributed lock.
// If the lock cannot be acquired, the function is not executed and (false, nil) is returned.
// Returns (true, error) if the function was executed, where error is the function's return value.
func (l *AnalysisCycleLock) WithLock(ctx context.Context, fn func() error) (bool, error) {
	acquired, err := l.TryAcquire(ctx)
	if err != nil {
		return false, err
	}
	if !acquired {
		return false, nil
	}

	defer func() {
		if releaseErr := l.Release(ctx); releaseErr != nil {
			l.logger.Warn().Err(releaseErr).Msg("Failed to release lock after execution")
		}
	}()

	return true, fn()
}
