// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// OrderflowDataProvider defines the contract for fetching orderflow/footprint data.
// This interface abstracts the exchange-specific implementation for fetching aggTrades
// and converting them to footprint candles.
type OrderflowDataProvider interface {
	// FetchFootprintCandles fetches footprint candles from the exchange.
	// symbol: Trading pair symbol (e.g., "BTCUSDT")
	// timeframe: Candle duration (e.g., 5*time.Minute)
	// limit: Number of candles to fetch
	// endTime: End time for the data range
	FetchFootprintCandles(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) ([]models.FootprintCandle, error)

	// IsRateLimited returns true if the provider is currently rate limited.
	// If rate limited, returns the time when requests can resume.
	IsRateLimited() (bool, time.Time)

	// CheckBanStatus makes a lightweight test request to check if we're currently banned.
	// Call this at startup before processing symbols.
	CheckBanStatus(ctx context.Context) error
}

// AggTrade represents a single aggregated trade from an exchange.
type AggTrade struct {
	AggTradeID   int64
	Price        float64
	Quantity     float64
	FirstTradeID int64
	LastTradeID  int64
	Timestamp    int64 // Unix milliseconds
	IsBuyerMaker bool  // true = sell aggressor, false = buy aggressor
}
