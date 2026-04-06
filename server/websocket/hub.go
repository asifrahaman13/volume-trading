// Package websocket provides WebSocket handlers for real-time data streaming.
package websocket

import (
	"sync"

	"github.com/gorilla/websocket"
)

// Client represents a connected WebSocket client.
type Client struct {
	ID     string
	Conn   *websocket.Conn
	Symbol string // Symbol this client is subscribed to
	Send   chan []byte
}

// Hub maintains the set of active clients and broadcasts messages.
type Hub struct {
	// Registered clients by symbol
	clients map[string]map[*Client]bool

	// Register requests from clients
	Register chan *Client

	// Unregister requests from clients
	Unregister chan *Client

	// Broadcast messages to clients subscribed to a symbol
	Broadcast chan *BroadcastMessage

	mu sync.RWMutex
}

// BroadcastMessage contains a message to broadcast to clients.
type BroadcastMessage struct {
	Symbol  string
	Message []byte
}

// NewHub creates a new Hub.
func NewHub() *Hub {
	return &Hub{
		clients:    make(map[string]map[*Client]bool),
		Register:   make(chan *Client),
		Unregister: make(chan *Client),
		Broadcast:  make(chan *BroadcastMessage, 256),
	}
}

// Run starts the hub's main loop.
func (h *Hub) Run() {
	for {
		select {
		case client := <-h.Register:
			h.mu.Lock()
			if h.clients[client.Symbol] == nil {
				h.clients[client.Symbol] = make(map[*Client]bool)
			}
			h.clients[client.Symbol][client] = true
			h.mu.Unlock()

		case client := <-h.Unregister:
			h.mu.Lock()
			if clients, ok := h.clients[client.Symbol]; ok {
				if _, ok := clients[client]; ok {
					delete(clients, client)
					close(client.Send)
					if len(clients) == 0 {
						delete(h.clients, client.Symbol)
					}
				}
			}
			h.mu.Unlock()

		case msg := <-h.Broadcast:
			h.mu.RLock()
			if clients, ok := h.clients[msg.Symbol]; ok {
				for client := range clients {
					select {
					case client.Send <- msg.Message:
					default:
						// Client buffer full, skip
					}
				}
			}
			h.mu.RUnlock()
		}
	}
}

// GetClientCount returns the number of clients subscribed to a symbol.
func (h *Hub) GetClientCount(symbol string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if clients, ok := h.clients[symbol]; ok {
		return len(clients)
	}
	return 0
}

// GetAllSymbols returns all symbols with active subscriptions.
func (h *Hub) GetAllSymbols() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	symbols := make([]string, 0, len(h.clients))
	for symbol := range h.clients {
		symbols = append(symbols, symbol)
	}
	return symbols
}
