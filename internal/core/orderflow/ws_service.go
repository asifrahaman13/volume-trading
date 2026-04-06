// Package orderflow provides the WebSocket-based orderflow service.
package orderflow

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/redis/go-redis/v9"
)

// WSService manages WebSocket-based orderflow analysis.
type WSService struct {
	wsManager *exchange.BinanceWSManager
	analyzer  *StreamingAnalyzer
	redis     *redis.Client
	cfg       WSServiceConfig
	log       *logger.Logger

	// Signal channel for external consumers
	signalChan chan *OrderflowSignalEvent

	// State
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// WSServiceConfig holds configuration for the WebSocket orderflow service.
type WSServiceConfig struct {
	// WebSocket settings
	WSEndpoint        string        `yaml:"ws_endpoint"`
	MaxSubscriptions  int           `yaml:"max_subscriptions"`
	SubscriptionTTL   time.Duration `yaml:"subscription_ttl"`
	ReconnectDelay    time.Duration `yaml:"reconnect_delay"`
	ReconnectMaxDelay time.Duration `yaml:"reconnect_max_delay"`
	PingInterval      time.Duration `yaml:"ping_interval"`

	// Candle settings
	CandleTimeframe time.Duration `yaml:"candle_timeframe"`

	// Redis settings
	SignalTTL time.Duration `yaml:"signal_ttl"`
	CandleTTL time.Duration `yaml:"candle_ttl"`

	// Orderflow algorithm config
	OrderflowConfig Config `yaml:"orderflow"`
}

// DefaultWSServiceConfig returns default configuration.
func DefaultWSServiceConfig() WSServiceConfig {
	return WSServiceConfig{
		WSEndpoint:        "wss://fstream.binance.com/stream",
		MaxSubscriptions:  150,
		SubscriptionTTL:   10 * time.Minute,
		ReconnectDelay:    5 * time.Second,
		ReconnectMaxDelay: 60 * time.Second,
		PingInterval:      30 * time.Second,
		CandleTimeframe:   time.Minute,
		SignalTTL:         5 * time.Minute,
		CandleTTL:         30 * time.Minute,
		OrderflowConfig:   DefaultConfig(),
	}
}

// OrderflowSignalEvent represents a signal event for external consumers.
type OrderflowSignalEvent struct {
	Symbol      string                          `json:"symbol"`
	VPLevelType string                          `json:"vp_level_type"`
	Signal      *models.CombinedOrderflowSignal `json:"signal"`
	Timestamp   time.Time                       `json:"timestamp"`
}

// NewWSService creates a new WebSocket orderflow service.
func NewWSService(cfg WSServiceConfig, redisClient *redis.Client, log *logger.Logger) *WSService {
	// Create WebSocket manager
	wsManager := exchange.NewBinanceWSManager(exchange.BinanceWSConfig{
		Endpoint:          cfg.WSEndpoint,
		MaxSubscriptions:  cfg.MaxSubscriptions,
		SubscriptionTTL:   cfg.SubscriptionTTL,
		ReconnectDelay:    cfg.ReconnectDelay,
		ReconnectMaxDelay: cfg.ReconnectMaxDelay,
		PingInterval:      cfg.PingInterval,
	})

	// Create streaming analyzer
	analyzer := NewStreamingAnalyzer(cfg.OrderflowConfig, wsManager, cfg.CandleTimeframe, log)

	svc := &WSService{
		wsManager:  wsManager,
		analyzer:   analyzer,
		redis:      redisClient,
		cfg:        cfg,
		log:        log,
		signalChan: make(chan *OrderflowSignalEvent, 100),
	}

	// Set signal handler
	analyzer.SetSignalHandler(svc.handleSignal)

	return svc
}

// Start starts the WebSocket orderflow service.
func (s *WSService) Start(ctx context.Context) error {
	s.ctx, s.cancel = context.WithCancel(ctx)

	// Start WebSocket manager
	if err := s.wsManager.Start(s.ctx); err != nil {
		return fmt.Errorf("start WebSocket manager: %w", err)
	}

	// Start signal processor
	s.wg.Add(1)
	go s.processSignals()

	// Start stats logger
	s.wg.Add(1)
	go s.logStats()

	s.log.Info().
		Str("endpoint", s.cfg.WSEndpoint).
		Dur("candle_timeframe", s.cfg.CandleTimeframe).
		Msg("🚀 WebSocket orderflow service started")

	return nil
}

// logStats periodically logs service statistics.
func (s *WSService) logStats() {
	defer s.wg.Done()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			stats := s.Stats()
			subs := stats["subscriptions"].(int)
			trades := stats["total_trades"].(int64)
			connected := stats["connected"].(bool)

			if subs > 0 {
				s.log.Info().
					Int("subscriptions", subs).
					Int64("total_trades", trades).
					Bool("connected", connected).
					Msg("📊 Orderflow stats")
			}
		}
	}
}

// Stop stops the WebSocket orderflow service.
func (s *WSService) Stop() {
	if s.cancel != nil {
		s.cancel()
	}

	s.wsManager.Stop()
	close(s.signalChan)
	s.wg.Wait()

	s.log.Info().Msg("🛑 WebSocket orderflow service stopped")
}

// Subscribe adds a symbol to monitor for orderflow signals.
func (s *WSService) Subscribe(symbol, vpLevelType string) error {
	// Add to streaming analyzer
	s.analyzer.AddSymbol(symbol, vpLevelType)

	// Subscribe via WebSocket
	return s.wsManager.Subscribe(symbol, vpLevelType)
}

// Unsubscribe removes a symbol from monitoring.
func (s *WSService) Unsubscribe(symbol string) {
	s.analyzer.RemoveSymbol(symbol)
	s.wsManager.Unsubscribe(symbol)
}

// RefreshSubscription refreshes the TTL for a symbol subscription.
func (s *WSService) RefreshSubscription(symbol, vpLevelType string) error {
	return s.wsManager.Subscribe(symbol, vpLevelType)
}

// GetSubscriptions returns current active subscriptions.
func (s *WSService) GetSubscriptions() map[string]*exchange.WSSubscription {
	return s.wsManager.GetSubscriptions()
}

// GetSignalChannel returns the channel for receiving signals.
func (s *WSService) GetSignalChannel() <-chan *OrderflowSignalEvent {
	return s.signalChan
}

// GetCandles returns the current candles for a symbol.
func (s *WSService) GetCandles(symbol string) []models.FootprintCandle {
	return s.analyzer.GetCandles(symbol)
}

// IsConnected returns true if WebSocket is connected.
func (s *WSService) IsConnected() bool {
	return s.wsManager.IsConnected()
}

// handleSignal processes a signal from the streaming analyzer.
func (s *WSService) handleSignal(symbol string, signal *models.CombinedOrderflowSignal) {
	// Get VP level type from analyzer
	s.analyzer.mu.RLock()
	vpLevelType := ""
	if analyzer, exists := s.analyzer.analyzers[symbol]; exists {
		vpLevelType = analyzer.VPLevelType
	}
	s.analyzer.mu.RUnlock()

	event := &OrderflowSignalEvent{
		Symbol:      symbol,
		VPLevelType: vpLevelType,
		Signal:      signal,
		Timestamp:   time.Now(),
	}

	// Send to channel (non-blocking)
	select {
	case s.signalChan <- event:
	default:
		s.log.Warn().Str("symbol", symbol).Msg("Signal channel full, dropping signal")
	}

	// Store in Redis
	if s.redis != nil {
		s.storeSignalInRedis(event)
	}
}

// storeSignalInRedis stores a signal in Redis.
func (s *WSService) storeSignalInRedis(event *OrderflowSignalEvent) {
	ctx := context.Background()

	// Store signal
	signalKey := fmt.Sprintf("orderflow:signal:%s", event.Symbol)
	data, err := json.Marshal(event)
	if err != nil {
		s.log.Error().Err(err).Str("symbol", event.Symbol).Msg("Failed to marshal signal")
		return
	}

	if err := s.redis.Set(ctx, signalKey, data, s.cfg.SignalTTL).Err(); err != nil {
		s.log.Error().Err(err).Str("symbol", event.Symbol).Msg("Failed to store signal in Redis")
		return
	}

	// Publish to channel for real-time consumers
	pubKey := "orderflow:signals"
	if err := s.redis.Publish(ctx, pubKey, data).Err(); err != nil {
		s.log.Debug().Err(err).Msg("Failed to publish signal")
	}

	s.log.Debug().
		Str("symbol", event.Symbol).
		Str("direction", event.Signal.Direction.String()).
		Msg("📤 Signal stored in Redis")
}

// processSignals processes signals from the channel.
func (s *WSService) processSignals() {
	defer s.wg.Done()

	for {
		select {
		case <-s.ctx.Done():
			return
		case event, ok := <-s.signalChan:
			if !ok {
				return
			}
			// Log signal
			s.log.Info().
				Str("symbol", event.Symbol).
				Str("vp_level", event.VPLevelType).
				Str("direction", event.Signal.Direction.String()).
				Float64("score", event.Signal.TotalScore).
				Int("patterns", len(event.Signal.Signals)).
				Msg("🎯 Orderflow signal received")
		}
	}
}

// GetLatestSignal retrieves the latest signal for a symbol from Redis.
func (s *WSService) GetLatestSignal(ctx context.Context, symbol string) (*OrderflowSignalEvent, error) {
	if s.redis == nil {
		return nil, fmt.Errorf("redis not configured")
	}

	signalKey := fmt.Sprintf("orderflow:signal:%s", symbol)
	data, err := s.redis.Get(ctx, signalKey).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		return nil, err
	}

	var event OrderflowSignalEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, err
	}

	return &event, nil
}

// StoreCandles stores candles in Redis for a symbol.
func (s *WSService) StoreCandles(ctx context.Context, symbol string) error {
	if s.redis == nil {
		return fmt.Errorf("redis not configured")
	}

	candles := s.analyzer.GetCandles(symbol)
	if len(candles) == 0 {
		return nil
	}

	candleKey := fmt.Sprintf("orderflow:candles:%s", symbol)
	data, err := json.Marshal(candles)
	if err != nil {
		return err
	}

	return s.redis.Set(ctx, candleKey, data, s.cfg.CandleTTL).Err()
}

// GetStoredCandles retrieves candles from Redis for a symbol.
func (s *WSService) GetStoredCandles(ctx context.Context, symbol string) ([]models.FootprintCandle, error) {
	if s.redis == nil {
		return nil, fmt.Errorf("redis not configured")
	}

	candleKey := fmt.Sprintf("orderflow:candles:%s", symbol)
	data, err := s.redis.Get(ctx, candleKey).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		return nil, err
	}

	var candles []models.FootprintCandle
	if err := json.Unmarshal(data, &candles); err != nil {
		return nil, err
	}

	return candles, nil
}

// SubscribeMultiple subscribes to multiple symbols at once (batch operation).
func (s *WSService) SubscribeMultiple(symbols map[string]string) error {
	// Add all symbols to streaming analyzer first
	for symbol, vpLevelType := range symbols {
		s.analyzer.AddSymbol(symbol, vpLevelType)
	}

	// Batch subscribe via WebSocket (single reconnect)
	added, err := s.wsManager.SubscribeBatch(symbols)
	if err != nil {
		return err
	}

	s.log.Info().
		Int("requested", len(symbols)).
		Int("added", added).
		Msg("📡 Batch subscription complete")

	return nil
}

// UnsubscribeAll removes all subscriptions.
func (s *WSService) UnsubscribeAll() {
	subs := s.wsManager.GetSubscriptions()
	for symbol := range subs {
		s.Unsubscribe(symbol)
	}
}

// Stats returns current service statistics.
func (s *WSService) Stats() map[string]interface{} {
	subs := s.wsManager.GetSubscriptions()

	var totalTrades int64
	for _, sub := range subs {
		totalTrades += sub.TradeCount
	}

	return map[string]interface{}{
		"connected":     s.wsManager.IsConnected(),
		"subscriptions": len(subs),
		"total_trades":  totalTrades,
	}
}
