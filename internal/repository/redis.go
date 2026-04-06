// Package repository provides generic data storage abstractions.
package repository

import (
	"context"
	"crypto/tls"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// RedisConfig holds Redis connection configuration.
type RedisConfig struct {
	Host      string
	Port      int
	DB        int
	Username  string
	Password  string
	KeyPrefix string
	TLS       bool // Enable TLS for cloud Redis
}

// RedisRepository provides generic Redis operations.
type RedisRepository struct {
	client    *redis.Client
	keyPrefix string
	logger    *logger.Logger
}

// Compile-time interface verification
var _ interfaces.RedisRepository = (*RedisRepository)(nil)

// NewRedisRepository creates a new Redis repository.
func NewRedisRepository(cfg RedisConfig, log *logger.Logger) (*RedisRepository, error) {
	opts := &redis.Options{
		Addr:     fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Username: cfg.Username,
		Password: cfg.Password,
		DB:       cfg.DB,

		// Connection pool settings
		PoolSize:        50,               // Max connections in pool
		MinIdleConns:    10,               // Min idle connections to maintain
		PoolTimeout:     30 * time.Second, // Wait time for connection from pool
		ConnMaxIdleTime: 5 * time.Minute,  // Close idle connections after this
		ConnMaxLifetime: 30 * time.Minute, // Max connection lifetime
	}

	// Enable TLS for cloud Redis connections
	if cfg.TLS {
		opts.TLSConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
		}
	}

	client := redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	log.Info().
		Str("host", cfg.Host).
		Int("port", cfg.Port).
		Int("db", cfg.DB).
		Int("pool_size", opts.PoolSize).
		Msg("✅ Redis connected")

	return &RedisRepository{
		client:    client,
		keyPrefix: cfg.KeyPrefix,
		logger:    log,
	}, nil
}

// Close closes the Redis connection.
func (r *RedisRepository) Close() error {
	r.logger.Info().Msg("🔌 Redis connection closed")
	return r.client.Close()
}

// Ping tests the Redis connection.
func (r *RedisRepository) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// GetClient returns the underlying Redis client for direct operations.
func (r *RedisRepository) GetClient() *redis.Client {
	return r.client
}

// GetKeyPrefix returns the configured key prefix.
func (r *RedisRepository) GetKeyPrefix() string {
	return r.keyPrefix
}

// BuildKey builds a key with the configured prefix.
func (r *RedisRepository) BuildKey(parts ...string) string {
	key := r.keyPrefix
	for _, part := range parts {
		key = fmt.Sprintf("%s:%s", key, part)
	}
	return key
}

// Get retrieves a value by key.
func (r *RedisRepository) Get(ctx context.Context, key string) (string, error) {
	data, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return data, nil
}

// Set stores a value with optional TTL.
func (r *RedisRepository) Set(ctx context.Context, key string, value string, ttl time.Duration) error {
	if ttl > 0 {
		return r.client.Set(ctx, key, value, ttl).Err()
	}
	return r.client.Set(ctx, key, value, 0).Err()
}

// Delete removes a key.
func (r *RedisRepository) Delete(ctx context.Context, key string) error {
	return r.client.Del(ctx, key).Err()
}

// Exists checks if a key exists.
func (r *RedisRepository) Exists(ctx context.Context, key string) (bool, error) {
	n, err := r.client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// Keys returns all keys matching a pattern.
func (r *RedisRepository) Keys(ctx context.Context, pattern string) ([]string, error) {
	return r.client.Keys(ctx, pattern).Result()
}

// GetTTL returns the remaining TTL for a key.
func (r *RedisRepository) GetTTL(ctx context.Context, key string) (time.Duration, error) {
	return r.client.TTL(ctx, key).Result()
}

// Expire sets a TTL on an existing key.
func (r *RedisRepository) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return r.client.Expire(ctx, key, ttl).Err()
}

// DeleteByPattern deletes all keys matching a pattern.
// Returns the number of keys deleted.
func (r *RedisRepository) DeleteByPattern(ctx context.Context, pattern string) (int64, error) {
	keys, err := r.client.Keys(ctx, pattern).Result()
	if err != nil {
		return 0, err
	}
	if len(keys) == 0 {
		return 0, nil
	}
	deleted, err := r.client.Del(ctx, keys...).Result()
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

// BulkSet stores multiple key-value pairs in a single pipeline operation.
// This is much more efficient than individual Set calls for large batches.
func (r *RedisRepository) BulkSet(ctx context.Context, items []models.BulkSetItem) error {
	if len(items) == 0 {
		return nil
	}

	pipe := r.client.Pipeline()

	for _, item := range items {
		if item.TTL > 0 {
			pipe.SetEx(ctx, item.Key, item.Value, item.TTL)
		} else {
			pipe.Set(ctx, item.Key, item.Value, 0)
		}
	}

	_, err := pipe.Exec(ctx)
	if err != nil {
		r.logger.Error().Err(err).Int("items", len(items)).Msg("Failed to execute bulk set pipeline")
		return err
	}

	r.logger.Debug().Int("items", len(items)).Msg("✅ Bulk set completed")
	return nil
}

// Publish publishes a message to a Redis channel.
func (r *RedisRepository) Publish(ctx context.Context, channel string, message string) error {
	return r.client.Publish(ctx, channel, message).Err()
}

// Subscribe subscribes to a Redis channel and returns a channel for receiving messages.
// The caller is responsible for closing the returned channel when done.
func (r *RedisRepository) Subscribe(ctx context.Context, channel string) (<-chan string, func(), error) {
	pubsub := r.client.Subscribe(ctx, channel)

	// Wait for subscription confirmation
	_, err := pubsub.Receive(ctx)
	if err != nil {
		pubsub.Close()
		return nil, nil, fmt.Errorf("failed to subscribe to channel %s: %w", channel, err)
	}

	msgChan := make(chan string, 100) // Buffered channel to prevent blocking

	// Start goroutine to forward messages
	go func() {
		defer close(msgChan)
		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				select {
				case msgChan <- msg.Payload:
				default:
					// Channel full, drop message (shouldn't happen with buffer)
					r.logger.Warn().Str("channel", channel).Msg("Message dropped - channel full")
				}
			}
		}
	}()

	// Return cleanup function
	cleanup := func() {
		pubsub.Close()
	}

	return msgChan, cleanup, nil
}
