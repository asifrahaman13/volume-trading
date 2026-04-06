// Package exchange provides exchange API implementations and factory functions.
package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

// BinanceWSManager manages WebSocket connections to Binance Futures.
type BinanceWSManager struct {
	baseURL string
	conn    *websocket.Conn
	connMu  sync.Mutex

	// Subscriptions
	subscriptions map[string]*WSSubscription
	subMu         sync.RWMutex

	// Callbacks
	onTrade func(symbol string, trade *WSAggTrade)

	// Connection state
	connected        bool
	reconnecting     bool
	firstTradeLogged bool
	ctx              context.Context
	cancel           context.CancelFunc

	// Config
	maxSubscriptions  int
	reconnectDelay    time.Duration
	reconnectMaxDelay time.Duration
	pingInterval      time.Duration
	subscriptionTTL   time.Duration
}

// WSSubscription represents an active WebSocket subscription.
type WSSubscription struct {
	Symbol       string
	VPLevelType  string // VAH, VAL, POC, HVN_TOP, etc.
	SubscribedAt time.Time
	ExpiresAt    time.Time
	TradeCount   int64
}

// WSAggTrade represents an aggregated trade from WebSocket.
type WSAggTrade struct {
	Symbol       string
	AggTradeID   int64
	Price        float64
	Quantity     float64
	FirstTradeID int64
	LastTradeID  int64
	Timestamp    time.Time
	IsBuyerMaker bool // true = sell aggressor, false = buy aggressor
}

// BinanceWSConfig holds WebSocket configuration.
type BinanceWSConfig struct {
	Endpoint          string
	MaxSubscriptions  int
	SubscriptionTTL   time.Duration
	ReconnectDelay    time.Duration
	ReconnectMaxDelay time.Duration
	PingInterval      time.Duration
}

// DefaultBinanceWSConfig returns default WebSocket configuration.
func DefaultBinanceWSConfig() BinanceWSConfig {
	return BinanceWSConfig{
		Endpoint:          "wss://fstream.binance.com/stream",
		MaxSubscriptions:  150, // Leave headroom below 200 limit
		SubscriptionTTL:   10 * time.Minute,
		ReconnectDelay:    5 * time.Second,
		ReconnectMaxDelay: 60 * time.Second,
		PingInterval:      30 * time.Second,
	}
}

// NewBinanceWSManager creates a new WebSocket manager.
func NewBinanceWSManager(cfg BinanceWSConfig) *BinanceWSManager {
	if cfg.Endpoint == "" {
		cfg.Endpoint = "wss://fstream.binance.com/stream"
	}
	if cfg.MaxSubscriptions <= 0 {
		cfg.MaxSubscriptions = 150
	}
	if cfg.SubscriptionTTL <= 0 {
		cfg.SubscriptionTTL = 10 * time.Minute
	}
	if cfg.ReconnectDelay <= 0 {
		cfg.ReconnectDelay = 5 * time.Second
	}
	if cfg.ReconnectMaxDelay <= 0 {
		cfg.ReconnectMaxDelay = 60 * time.Second
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = 30 * time.Second
	}

	return &BinanceWSManager{
		baseURL:           cfg.Endpoint,
		subscriptions:     make(map[string]*WSSubscription),
		maxSubscriptions:  cfg.MaxSubscriptions,
		reconnectDelay:    cfg.ReconnectDelay,
		reconnectMaxDelay: cfg.ReconnectMaxDelay,
		pingInterval:      cfg.PingInterval,
		subscriptionTTL:   cfg.SubscriptionTTL,
	}
}

// SetTradeHandler sets the callback for incoming trades.
func (m *BinanceWSManager) SetTradeHandler(handler func(symbol string, trade *WSAggTrade)) {
	m.onTrade = handler
}

// Start connects to WebSocket and begins processing messages.
func (m *BinanceWSManager) Start(ctx context.Context) error {
	m.ctx, m.cancel = context.WithCancel(ctx)

	// Start subscription expiry checker
	go m.expiryChecker()

	// Start ping/pong handler
	go m.pingHandler()

	log.Info().
		Str("endpoint", m.baseURL).
		Int("max_subscriptions", m.maxSubscriptions).
		Dur("subscription_ttl", m.subscriptionTTL).
		Msg("🔌 WebSocket manager started")

	return nil
}

// Stop closes the WebSocket connection and cleans up.
func (m *BinanceWSManager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}

	m.connMu.Lock()
	if m.conn != nil {
		m.conn.Close()
		m.conn = nil
	}
	m.connected = false
	m.connMu.Unlock()

	log.Info().Msg("🔌 WebSocket manager stopped")
}

// Subscribe adds a symbol to the subscription list.
// Note: Call SubscribeMultiple for batch subscriptions to avoid reconnecting for each symbol.
func (m *BinanceWSManager) Subscribe(symbol, vpLevelType string) error {
	symbol = strings.ToLower(symbol)

	m.subMu.Lock()

	// Check if already subscribed
	if sub, exists := m.subscriptions[symbol]; exists {
		// Refresh expiry
		sub.ExpiresAt = time.Now().Add(m.subscriptionTTL)
		sub.VPLevelType = vpLevelType
		m.subMu.Unlock()
		return nil
	}

	// Check subscription limit
	if len(m.subscriptions) >= m.maxSubscriptions {
		m.subMu.Unlock()
		return fmt.Errorf("max subscriptions reached (%d)", m.maxSubscriptions)
	}

	// Add subscription
	m.subscriptions[symbol] = &WSSubscription{
		Symbol:       symbol,
		VPLevelType:  vpLevelType,
		SubscribedAt: time.Now(),
		ExpiresAt:    time.Now().Add(m.subscriptionTTL),
	}

	log.Info().
		Str("symbol", symbol).
		Str("vp_level", vpLevelType).
		Int("total_subs", len(m.subscriptions)).
		Msg("📡 Subscribed to symbol")

	m.subMu.Unlock()

	// Reconnect with new subscription list
	return m.reconnect()
}

// SubscribeBatch adds multiple symbols at once and reconnects only once.
func (m *BinanceWSManager) SubscribeBatch(symbols map[string]string) (added int, err error) {
	m.subMu.Lock()

	for symbol, vpLevelType := range symbols {
		symbol = strings.ToLower(symbol)

		// Check if already subscribed
		if sub, exists := m.subscriptions[symbol]; exists {
			// Refresh expiry
			sub.ExpiresAt = time.Now().Add(m.subscriptionTTL)
			sub.VPLevelType = vpLevelType
			continue
		}

		// Check subscription limit
		if len(m.subscriptions) >= m.maxSubscriptions {
			m.subMu.Unlock()
			log.Warn().
				Int("max", m.maxSubscriptions).
				Int("requested", len(symbols)).
				Int("added", added).
				Msg("⚠️ Max subscriptions reached during batch")
			// Still reconnect with what we have
			return added, m.reconnect()
		}

		// Add subscription
		m.subscriptions[symbol] = &WSSubscription{
			Symbol:       symbol,
			VPLevelType:  vpLevelType,
			SubscribedAt: time.Now(),
			ExpiresAt:    time.Now().Add(m.subscriptionTTL),
		}
		added++
	}

	m.subMu.Unlock()

	if added > 0 {
		log.Info().
			Int("added", added).
			Int("total_subs", len(m.subscriptions)).
			Msg("📡 Batch subscribed to symbols")
	}

	// Reconnect once with all new subscriptions
	return added, m.reconnect()
}

// Unsubscribe removes a symbol from the subscription list.
func (m *BinanceWSManager) Unsubscribe(symbol string) {
	symbol = strings.ToLower(symbol)

	m.subMu.Lock()
	defer m.subMu.Unlock()

	if _, exists := m.subscriptions[symbol]; exists {
		delete(m.subscriptions, symbol)
		log.Info().
			Str("symbol", symbol).
			Int("total_subs", len(m.subscriptions)).
			Msg("📡 Unsubscribed from symbol")

		// Reconnect with updated subscription list
		go m.reconnect()
	}
}

// GetSubscriptions returns current subscriptions.
func (m *BinanceWSManager) GetSubscriptions() map[string]*WSSubscription {
	m.subMu.RLock()
	defer m.subMu.RUnlock()

	result := make(map[string]*WSSubscription, len(m.subscriptions))
	for k, v := range m.subscriptions {
		result[k] = v
	}
	return result
}

// IsConnected returns true if WebSocket is connected.
func (m *BinanceWSManager) IsConnected() bool {
	m.connMu.Lock()
	defer m.connMu.Unlock()
	return m.connected
}

// reconnect establishes a new WebSocket connection with current subscriptions.
func (m *BinanceWSManager) reconnect() error {
	m.connMu.Lock()
	if m.reconnecting {
		m.connMu.Unlock()
		return nil
	}
	m.reconnecting = true
	m.connMu.Unlock()

	defer func() {
		m.connMu.Lock()
		m.reconnecting = false
		m.connMu.Unlock()
	}()

	// Close existing connection
	m.connMu.Lock()
	if m.conn != nil {
		m.conn.Close()
		m.conn = nil
	}
	m.connected = false
	m.connMu.Unlock()

	// Get current subscriptions
	m.subMu.RLock()
	if len(m.subscriptions) == 0 {
		m.subMu.RUnlock()
		log.Debug().Msg("No subscriptions, skipping connection")
		return nil
	}

	streams := make([]string, 0, len(m.subscriptions))
	for symbol := range m.subscriptions {
		streams = append(streams, fmt.Sprintf("%s@aggTrade", symbol))
	}
	m.subMu.RUnlock()

	// Build URL with streams
	wsURL := fmt.Sprintf("%s?streams=%s", m.baseURL, strings.Join(streams, "/"))

	log.Info().
		Int("streams", len(streams)).
		Msg("🔌 Connecting to Binance WebSocket...")

	// Parse and connect
	u, err := url.Parse(wsURL)
	if err != nil {
		return fmt.Errorf("parse URL: %w", err)
	}

	conn, _, err := websocket.DefaultDialer.DialContext(m.ctx, u.String(), nil)
	if err != nil {
		return fmt.Errorf("dial WebSocket: %w", err)
	}

	m.connMu.Lock()
	m.conn = conn
	m.connected = true
	m.connMu.Unlock()

	log.Info().
		Int("streams", len(streams)).
		Msg("✅ WebSocket connected")

	// Start message reader
	go m.readMessages()

	return nil
}

// readMessages reads and processes incoming WebSocket messages.
func (m *BinanceWSManager) readMessages() {
	for {
		select {
		case <-m.ctx.Done():
			return
		default:
		}

		m.connMu.Lock()
		conn := m.conn
		m.connMu.Unlock()

		if conn == nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}

		_, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Info().Msg("WebSocket closed normally")
				return
			}

			log.Warn().Err(err).Msg("WebSocket read error, reconnecting...")
			m.handleDisconnect()
			return
		}

		m.processMessage(message)
	}
}

// processMessage parses and handles a WebSocket message.
func (m *BinanceWSManager) processMessage(data []byte) {
	// Binance combined stream format
	var msg struct {
		Stream string          `json:"stream"`
		Data   json.RawMessage `json:"data"`
	}

	if err := json.Unmarshal(data, &msg); err != nil {
		log.Debug().Err(err).Msg("Failed to parse WebSocket message")
		return
	}

	// Parse aggTrade data
	if strings.HasSuffix(msg.Stream, "@aggTrade") {
		var trade struct {
			EventType    string `json:"e"`
			EventTime    int64  `json:"E"`
			Symbol       string `json:"s"`
			AggTradeID   int64  `json:"a"`
			Price        string `json:"p"`
			Quantity     string `json:"q"`
			FirstTradeID int64  `json:"f"`
			LastTradeID  int64  `json:"l"`
			TradeTime    int64  `json:"T"`
			IsBuyerMaker bool   `json:"m"`
		}

		if err := json.Unmarshal(msg.Data, &trade); err != nil {
			log.Debug().Err(err).Msg("Failed to parse aggTrade")
			return
		}

		// Convert to WSAggTrade
		price := parseFloat(trade.Price)
		qty := parseFloat(trade.Quantity)

		wsTrade := &WSAggTrade{
			Symbol:       trade.Symbol,
			AggTradeID:   trade.AggTradeID,
			Price:        price,
			Quantity:     qty,
			FirstTradeID: trade.FirstTradeID,
			LastTradeID:  trade.LastTradeID,
			Timestamp:    time.UnixMilli(trade.TradeTime),
			IsBuyerMaker: trade.IsBuyerMaker,
		}

		// Update trade count
		symbol := strings.ToLower(trade.Symbol)
		m.subMu.Lock()
		if sub, exists := m.subscriptions[symbol]; exists {
			sub.TradeCount++
		}
		m.subMu.Unlock()

		// Log first trade to confirm data is flowing
		if !m.firstTradeLogged {
			m.firstTradeLogged = true
			log.Info().
				Str("symbol", trade.Symbol).
				Float64("price", price).
				Float64("qty", qty).
				Msg("✅ First trade received - WebSocket data flowing!")
		}

		// Call handler
		if m.onTrade != nil {
			m.onTrade(trade.Symbol, wsTrade)
		}
	}
}

// handleDisconnect handles WebSocket disconnection with exponential backoff.
func (m *BinanceWSManager) handleDisconnect() {
	m.connMu.Lock()
	m.connected = false
	if m.conn != nil {
		m.conn.Close()
		m.conn = nil
	}
	m.connMu.Unlock()

	delay := m.reconnectDelay
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(delay):
		}

		log.Info().Dur("delay", delay).Msg("🔄 Attempting to reconnect...")

		if err := m.reconnect(); err != nil {
			log.Warn().Err(err).Msg("Reconnection failed")
			delay = delay * 2
			if delay > m.reconnectMaxDelay {
				delay = m.reconnectMaxDelay
			}
			continue
		}

		log.Info().Msg("✅ Reconnected successfully")
		return
	}
}

// expiryChecker periodically removes expired subscriptions.
func (m *BinanceWSManager) expiryChecker() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.checkExpiredSubscriptions()
		}
	}
}

// checkExpiredSubscriptions removes subscriptions that have expired.
func (m *BinanceWSManager) checkExpiredSubscriptions() {
	m.subMu.Lock()
	defer m.subMu.Unlock()

	now := time.Now()
	expired := make([]string, 0)

	for symbol, sub := range m.subscriptions {
		if now.After(sub.ExpiresAt) {
			expired = append(expired, symbol)
		}
	}

	if len(expired) == 0 {
		return
	}

	for _, symbol := range expired {
		delete(m.subscriptions, symbol)
		log.Info().
			Str("symbol", symbol).
			Msg("📡 Subscription expired")
	}

	// Reconnect with updated list
	go m.reconnect()
}

// pingHandler sends periodic pings to keep connection alive.
func (m *BinanceWSManager) pingHandler() {
	ticker := time.NewTicker(m.pingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.connMu.Lock()
			conn := m.conn
			m.connMu.Unlock()

			if conn != nil {
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					log.Debug().Err(err).Msg("Ping failed")
				}
			}
		}
	}
}

// parseFloat parses a string to float64.
func parseFloat(s string) float64 {
	var f float64
	fmt.Sscanf(s, "%f", &f)
	return f
}
