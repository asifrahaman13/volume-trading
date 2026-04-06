// Package websocket provides WebSocket handlers for real-time data streaming.
package websocket

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

// KlineHandler handles WebSocket connections for real-time kline (candlestick) data.
type KlineHandler struct {
	hub          *Hub
	binanceConns map[string]*binanceKlineConn // symbol+timeframe -> connection
	connMu       sync.RWMutex
	ctx          context.Context
	cancel       context.CancelFunc
}

// binanceKlineConn represents a connection to Binance kline stream.
type binanceKlineConn struct {
	symbol    string
	timeframe string
	conn      *websocket.Conn
	clients   int
	cancel    context.CancelFunc
}

// KlineUpdate is sent to clients via WebSocket.
type KlineUpdate struct {
	Type      string       `json:"type"` // "kline"
	Symbol    string       `json:"symbol"`
	Timeframe string       `json:"timeframe"`
	Kline     *KlineCandle `json:"kline"`
}

// KlineCandle represents a candlestick from Binance.
type KlineCandle struct {
	Time     int64   `json:"time"` // Unix timestamp (seconds)
	Open     float64 `json:"open"`
	High     float64 `json:"high"`
	Low      float64 `json:"low"`
	Close    float64 `json:"close"`
	Volume   float64 `json:"volume"`
	IsClosed bool    `json:"isClosed"` // true if candle is finalized
}

// NewKlineHandler creates a new kline WebSocket handler.
func NewKlineHandler() *KlineHandler {
	ctx, cancel := context.WithCancel(context.Background())

	return &KlineHandler{
		hub:          NewHub(),
		binanceConns: make(map[string]*binanceKlineConn),
		ctx:          ctx,
		cancel:       cancel,
	}
}

// Start starts the kline handler.
func (h *KlineHandler) Start() error {
	go h.hub.Run()
	log.Info().Msg("🔌 Kline WebSocket handler started")
	return nil
}

// Stop stops the kline handler.
func (h *KlineHandler) Stop() {
	h.cancel()

	// Close all Binance connections
	h.connMu.Lock()
	for _, conn := range h.binanceConns {
		if conn.conn != nil {
			conn.conn.Close()
		}
		if conn.cancel != nil {
			conn.cancel()
		}
	}
	h.binanceConns = make(map[string]*binanceKlineConn)
	h.connMu.Unlock()

	log.Info().Msg("🔌 Kline WebSocket handler stopped")
}

// HandleWebSocket handles incoming WebSocket connections for kline data.
func (h *KlineHandler) HandleWebSocket(c *gin.Context) {
	symbol := strings.ToUpper(c.Query("symbol"))
	timeframe := c.Query("timeframe")

	if symbol == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "symbol required"})
		return
	}
	if timeframe == "" {
		timeframe = "1m" // Default to 1 minute
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Error().Err(err).Msg("WebSocket upgrade failed")
		return
	}

	// Create unique key for symbol+timeframe
	streamKey := fmt.Sprintf("%s_%s", symbol, timeframe)

	client := &Client{
		ID:     uuid.New().String(),
		Conn:   conn,
		Symbol: streamKey, // Use streamKey as the "symbol" for hub routing
		Send:   make(chan []byte, 256),
	}

	h.hub.Register <- client

	// Subscribe to Binance kline stream
	go func() {
		time.Sleep(50 * time.Millisecond) // Allow hub to process registration
		h.subscribeBinanceKline(symbol, timeframe, streamKey)
	}()

	log.Info().
		Str("client_id", client.ID).
		Str("symbol", symbol).
		Str("timeframe", timeframe).
		Msg("📡 Client connected to kline stream")

	go h.writePump(client)
	go h.readPump(client, symbol, timeframe, streamKey)
}

// subscribeBinanceKline subscribes to Binance kline WebSocket stream.
func (h *KlineHandler) subscribeBinanceKline(symbol, timeframe, streamKey string) {
	h.connMu.Lock()

	// Check if already connected
	if existing, ok := h.binanceConns[streamKey]; ok {
		existing.clients++
		h.connMu.Unlock()
		log.Debug().Str("stream", streamKey).Int("clients", existing.clients).Msg("Reusing existing Binance kline connection")
		return
	}

	// Create new connection
	ctx, cancel := context.WithCancel(h.ctx)
	binConn := &binanceKlineConn{
		symbol:    symbol,
		timeframe: timeframe,
		clients:   1,
		cancel:    cancel,
	}
	h.binanceConns[streamKey] = binConn
	h.connMu.Unlock()

	// Connect to Binance in background
	go h.connectToBinanceKline(ctx, binConn, streamKey)
}

// connectToBinanceKline establishes connection to Binance kline stream.
func (h *KlineHandler) connectToBinanceKline(ctx context.Context, binConn *binanceKlineConn, streamKey string) {
	symbol := strings.ToLower(binConn.symbol)
	timeframe := binConn.timeframe

	// Binance kline stream URL
	streamName := fmt.Sprintf("%s@kline_%s", symbol, timeframe)
	wsURL := fmt.Sprintf("wss://fstream.binance.com/ws/%s", streamName)

	log.Info().
		Str("symbol", binConn.symbol).
		Str("timeframe", timeframe).
		Str("url", wsURL).
		Msg("🔌 Connecting to Binance kline stream...")

	u, err := url.Parse(wsURL)
	if err != nil {
		log.Error().Err(err).Msg("Failed to parse Binance WebSocket URL")
		return
	}

	conn, _, err := websocket.DefaultDialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		log.Error().Err(err).Str("stream", streamKey).Msg("Failed to connect to Binance kline stream")
		// Retry after delay
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
			go h.connectToBinanceKline(ctx, binConn, streamKey)
		}
		return
	}

	h.connMu.Lock()
	binConn.conn = conn
	h.connMu.Unlock()

	log.Info().
		Str("symbol", binConn.symbol).
		Str("timeframe", timeframe).
		Msg("✅ Connected to Binance kline stream")

	// Read messages
	h.readBinanceKline(ctx, binConn, streamKey)
}

// readBinanceKline reads kline messages from Binance and broadcasts to clients.
func (h *KlineHandler) readBinanceKline(ctx context.Context, binConn *binanceKlineConn, streamKey string) {
	defer func() {
		h.connMu.Lock()
		if binConn.conn != nil {
			binConn.conn.Close()
			binConn.conn = nil
		}
		h.connMu.Unlock()
	}()

	firstKline := true

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		h.connMu.RLock()
		conn := binConn.conn
		h.connMu.RUnlock()

		if conn == nil {
			return
		}

		_, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Info().Str("stream", streamKey).Msg("Binance kline WebSocket closed normally")
				return
			}
			log.Warn().Err(err).Str("stream", streamKey).Msg("Binance kline read error, reconnecting...")

			// Reconnect
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				go h.connectToBinanceKline(ctx, binConn, streamKey)
			}
			return
		}

		// Parse Binance kline message
		var klineMsg struct {
			EventType string `json:"e"`
			EventTime int64  `json:"E"`
			Symbol    string `json:"s"`
			Kline     struct {
				StartTime   int64  `json:"t"`
				EndTime     int64  `json:"T"`
				Symbol      string `json:"s"`
				Interval    string `json:"i"`
				Open        string `json:"o"`
				Close       string `json:"c"`
				High        string `json:"h"`
				Low         string `json:"l"`
				Volume      string `json:"v"`
				IsClosed    bool   `json:"x"`
				QuoteVolume string `json:"q"`
			} `json:"k"`
		}

		if err := json.Unmarshal(message, &klineMsg); err != nil {
			log.Debug().Err(err).Msg("Failed to parse Binance kline message")
			continue
		}

		if klineMsg.EventType != "kline" {
			continue
		}

		// Convert to KlineCandle
		kline := &KlineCandle{
			Time:     klineMsg.Kline.StartTime / 1000, // Convert ms to seconds
			Open:     parseFloatStr(klineMsg.Kline.Open),
			High:     parseFloatStr(klineMsg.Kline.High),
			Low:      parseFloatStr(klineMsg.Kline.Low),
			Close:    parseFloatStr(klineMsg.Kline.Close),
			Volume:   parseFloatStr(klineMsg.Kline.Volume),
			IsClosed: klineMsg.Kline.IsClosed,
		}

		// Log first kline
		if firstKline {
			firstKline = false
			log.Info().
				Str("symbol", binConn.symbol).
				Str("timeframe", binConn.timeframe).
				Float64("close", kline.Close).
				Msg("✅ First kline received - stream active!")
		}

		// Create update message
		update := &KlineUpdate{
			Type:      "kline",
			Symbol:    strings.ToUpper(klineMsg.Symbol),
			Timeframe: binConn.timeframe,
			Kline:     kline,
		}

		data, err := json.Marshal(update)
		if err != nil {
			continue
		}

		// Broadcast to all clients subscribed to this stream
		h.hub.Broadcast <- &BroadcastMessage{
			Symbol:  streamKey,
			Message: data,
		}
	}
}

// unsubscribeBinanceKline decrements client count and closes connection if no clients.
func (h *KlineHandler) unsubscribeBinanceKline(streamKey string) {
	h.connMu.Lock()
	defer h.connMu.Unlock()

	binConn, ok := h.binanceConns[streamKey]
	if !ok {
		return
	}

	binConn.clients--
	if binConn.clients <= 0 {
		if binConn.cancel != nil {
			binConn.cancel()
		}
		if binConn.conn != nil {
			binConn.conn.Close()
		}
		delete(h.binanceConns, streamKey)
		log.Info().Str("stream", streamKey).Msg("🔌 Closed Binance kline connection (no clients)")
	}
}

// writePump pumps messages from the hub to the WebSocket connection.
func (h *KlineHandler) writePump(client *Client) {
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
func (h *KlineHandler) readPump(client *Client, symbol, timeframe, streamKey string) {
	defer func() {
		h.hub.Unregister <- client
		client.Conn.Close()
		h.unsubscribeBinanceKline(streamKey)

		log.Info().
			Str("client_id", client.ID).
			Str("symbol", symbol).
			Str("timeframe", timeframe).
			Msg("📡 Client disconnected from kline stream")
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
				log.Debug().Err(err).Msg("Kline WebSocket read error")
			}
			break
		}
	}
}

// parseFloatStr parses a string to float64.
func parseFloatStr(s string) float64 {
	var f float64
	fmt.Sscanf(s, "%f", &f)
	return f
}
