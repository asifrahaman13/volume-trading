// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/redis/go-redis/v9"
)

// =============================================================================
// Redis Repository Interface
// =============================================================================

// RedisRepository defines the contract for Redis operations.
type RedisRepository interface {
	// Connection management
	Close() error
	Ping(ctx context.Context) error
	GetClient() *redis.Client
	GetKeyPrefix() string

	// Key operations
	BuildKey(parts ...string) string
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key string, value string, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Exists(ctx context.Context, key string) (bool, error)
	Keys(ctx context.Context, pattern string) ([]string, error)
	GetTTL(ctx context.Context, key string) (time.Duration, error)
	Expire(ctx context.Context, key string, ttl time.Duration) error
	DeleteByPattern(ctx context.Context, pattern string) (int64, error)

	// Bulk operations
	BulkSet(ctx context.Context, items []models.BulkSetItem) error

	// Pub/Sub
	Publish(ctx context.Context, channel string, message string) error
	Subscribe(ctx context.Context, channel string) (<-chan string, func(), error)
}

// =============================================================================
// Telegram Repository Interface
// =============================================================================

// TelegramRepository defines the contract for Telegram operations.
type TelegramRepository interface {
	// Connection management
	Connect(ctx context.Context) error
	Close() error
	IsConnected() bool
	SaveSession() error

	// Messaging
	SendMessage(ctx context.Context, text string) (int, error)
	SendHTMLMessage(ctx context.Context, text string) (int, error)
	SendPhoto(ctx context.Context, photoData []byte, filename, caption string) (int, error)
	SendMediaGroup(ctx context.Context, photos []models.PhotoInput) ([]int, error)
}
