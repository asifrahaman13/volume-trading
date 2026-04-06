// Package websocket provides WebSocket handlers for real-time data streaming.
package websocket

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"

	"github.com/asifr/quant-trading/internal/exchange"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow all origins for development
	},
}

// FootprintHandler handles WebSocket connections for real-time footprint data.
type FootprintHandler struct {
	hub         *Hub
	binanceWS   *exchange.BinanceWSManager
	aggregators map[string]*FootprintAggregator
	aggMu       sync.RWMutex
	ctx         context.Context
	cancel      context.CancelFunc
}

// FootprintBubble represents a single bubble in the footprint chart.
type FootprintBubble struct {
	Price     float64 `json:"price"`
	BuyVol    float64 `json:"buyVol"`
	SellVol   float64 `json:"sellVol"`
	Delta     float64 `json:"delta"`     // buyVol - sellVol
	TotalVol  float64 `json:"totalVol"`  // buyVol + sellVol
	Imbalance float64 `json:"imbalance"` // ratio of dominant side
	IsBuyer   bool    `json:"isBuyer"`   // true if buyers dominant
}

// FootprintCandle represents a candle with footprint data.
type FootprintCandle struct {
	Symbol    string            `json:"symbol"`
	Timestamp int64             `json:"timestamp"` // Unix ms
	Open      float64           `json:"open"`
	High      float64           `json:"high"`
	Low       float64           `json:"low"`
	Close     float64           `json:"close"`
	Volume    float64           `json:"volume"`
	Delta     float64           `json:"delta"`   // Total candle delta
	Bubbles   []FootprintBubble `json:"bubbles"` // Bubbles at each price level
}

// FootprintUpdate is sent to clients via WebSocket.
type FootprintUpdate struct {
	Type   string          `json:"type"` // "candle" or "trade"
	Symbol string          `json:"symbol"`
	Candle FootprintCandle `json:"candle,omitempty"`
	Trade  *TradeUpdate    `json:"trade,omitempty"`
}

// TradeUpdate represents a single trade for real-time bubble updates.
type TradeUpdate struct {
	Price    float64 `json:"price"`
	Quantity float64 `json:"quantity"`
	IsBuyer  bool    `json:"isBuyer"` // true = buyer aggressor (market buy)
	Time     int64   `json:"time"`    // Unix ms
}

// NewFootprintHandler creates a new footprint WebSocket handler.
func NewFootprintHandler() *FootprintHandler {
	ctx, cancel := context.WithCancel(context.Background())

	h := &FootprintHandler{
		hub:         NewHub(),
		aggregators: make(map[string]*FootprintAggregator),
		ctx:         ctx,
		cancel:      cancel,
	}

	// Create Binance WebSocket manager
	h.binanceWS = exchange.NewBinanceWSManager(exchange.BinanceWSConfig{
		Endpoint:          "wss://fstream.binance.com/stream",
		MaxSubscriptions:  50, // Limit for chart subscriptions
		SubscriptionTTL:   30 * time.Minute,
		ReconnectDelay:    5 * time.Second,
		ReconnectMaxDelay: 60 * time.Second,
		PingInterval:      30 * time.Second,
	})

	// Set trade handler
	h.binanceWS.SetTradeHandler(h.handleTrade)

	return h
}

// Start starts the footprint handler.
func (h *FootprintHandler) Start() error {
	// Start the hub
	go h.hub.Run()

	// Start Binance WebSocket manager
	if err := h.binanceWS.Start(h.ctx); err != nil {
		return err
	}

	// Start periodic candle broadcaster
	go h.candleBroadcaster()

	log.Info().Msg("🔌 Footprint WebSocket handler started")
	return nil
}

// Stop stops the footprint handler.
func (h *FootprintHandler) Stop() {
	h.cancel()
	h.binanceWS.Stop()
	log.Info().Msg("🔌 Footprint WebSocket handler stopped")
}

// HandleWebSocket handles incoming WebSocket connections.
func (h *FootprintHandler) HandleWebSocket(c *gin.Context) {
	symbol := strings.ToUpper(c.Query("symbol"))
	if symbol == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "symbol required"})
		return
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Error().Err(err).Msg("WebSocket upgrade failed")
		return
	}

	client := &Client{
		ID:     uuid.New().String(),
		Conn:   conn,
		Symbol: symbol,
		Send:   make(chan []byte, 256),
	}

	h.hub.Register <- client

	// Wait a moment for registration to complete, then subscribe
	// We need to subscribe regardless since this might be the first client
	go func() {
		time.Sleep(50 * time.Millisecond) // Allow hub to process registration
		h.subscribeSymbol(symbol)

		log.Info().
			Str("client_id", client.ID).
			Str("symbol", symbol).
			Int("total_clients", h.hub.GetClientCount(symbol)).
			Msg("📡 Client connected to footprint stream")
	}()

	// Start goroutines for reading and writing
	go h.writePump(client)
	go h.readPump(client)
}

// subscribeSymbol subscribes to Binance WebSocket for a symbol.
func (h *FootprintHandler) subscribeSymbol(symbol string) {
	symbol = strings.ToLower(symbol) // Binance uses lowercase

	// Create aggregator for this symbol (use uppercase for consistency)
	upperSymbol := strings.ToUpper(symbol)
	h.aggMu.Lock()
	if _, exists := h.aggregators[upperSymbol]; !exists {
		h.aggregators[upperSymbol] = NewFootprintAggregator(upperSymbol, 5*time.Second) // 5-second candles
		log.Info().Str("symbol", upperSymbol).Msg("📊 Created footprint aggregator")
	}
	h.aggMu.Unlock()

	// Subscribe to Binance (uses lowercase)
	log.Info().Str("symbol", symbol).Msg("🔌 Subscribing to Binance aggTrade stream...")
	if err := h.binanceWS.Subscribe(symbol, "footprint"); err != nil {
		log.Error().Err(err).Str("symbol", symbol).Msg("Failed to subscribe to Binance")
	} else {
		log.Info().Str("symbol", symbol).Bool("connected", h.binanceWS.IsConnected()).Msg("✅ Subscribed to Binance")
	}
}

// unsubscribeSymbol unsubscribes from Binance WebSocket for a symbol.
func (h *FootprintHandler) unsubscribeSymbol(symbol string) {
	h.binanceWS.Unsubscribe(symbol)

	h.aggMu.Lock()
	delete(h.aggregators, symbol)
	h.aggMu.Unlock()
}

// handleTrade processes incoming trades from Binance.
func (h *FootprintHandler) handleTrade(symbol string, trade *exchange.WSAggTrade) {
	symbol = strings.ToUpper(symbol)

	// Get aggregator
	h.aggMu.RLock()
	agg, exists := h.aggregators[symbol]
	h.aggMu.RUnlock()

	if !exists {
		log.Debug().Str("symbol", symbol).Msg("No aggregator for symbol")
		return
	}

	// Add trade to aggregator
	isBuyer := !trade.IsBuyerMaker // IsBuyerMaker=true means seller aggressor
	agg.AddTrade(trade.Price, trade.Quantity, isBuyer, trade.Timestamp)

	// Broadcast real-time trade update for immediate bubble rendering
	tradeUpdate := &FootprintUpdate{
		Type:   "trade",
		Symbol: symbol,
		Trade: &TradeUpdate{
			Price:    trade.Price,
			Quantity: trade.Quantity,
			IsBuyer:  isBuyer,
			Time:     trade.Timestamp.UnixMilli(),
		},
	}

	data, _ := json.Marshal(tradeUpdate)
	h.hub.Broadcast <- &BroadcastMessage{
		Symbol:  symbol,
		Message: data,
	}

	log.Debug().
		Str("symbol", symbol).
		Float64("price", trade.Price).
		Float64("qty", trade.Quantity).
		Bool("buyer", isBuyer).
		Msg("📈 Trade broadcast")
}

// candleBroadcaster periodically broadcasts completed candles.
func (h *FootprintHandler) candleBroadcaster() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-h.ctx.Done():
			return
		case <-ticker.C:
			h.broadcastCandles()
		}
	}
}

// broadcastCandles broadcasts current candle state to all clients.
func (h *FootprintHandler) broadcastCandles() {
	h.aggMu.RLock()
	defer h.aggMu.RUnlock()

	for symbol, agg := range h.aggregators {
		candle := agg.GetCurrentCandle()
		if candle == nil {
			continue
		}

		update := &FootprintUpdate{
			Type:   "candle",
			Symbol: symbol,
			Candle: *candle,
		}

		data, err := json.Marshal(update)
		if err != nil {
			continue
		}

		h.hub.Broadcast <- &BroadcastMessage{
			Symbol:  symbol,
			Message: data,
		}
	}
}

// writePump pumps messages from the hub to the WebSocket connection.
func (h *FootprintHandler) writePump(client *Client) {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		client.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-client.Send:
			client.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				client.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			if err := client.Conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}

		case <-ticker.C:
			client.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := client.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// readPump pumps messages from the WebSocket connection to the hub.
func (h *FootprintHandler) readPump(client *Client) {
	defer func() {
		h.hub.Unregister <- client
		client.Conn.Close()

		// Unsubscribe from Binance if no more clients for this symbol
		if h.hub.GetClientCount(client.Symbol) == 0 {
			h.unsubscribeSymbol(client.Symbol)
		}

		log.Info().
			Str("client_id", client.ID).
			Str("symbol", client.Symbol).
			Msg("📡 Client disconnected from footprint stream")
	}()

	client.Conn.SetReadLimit(512)
	client.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	client.Conn.SetPongHandler(func(string) error {
		client.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		_, _, err := client.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Debug().Err(err).Msg("WebSocket read error")
			}
			break
		}
	}
}
