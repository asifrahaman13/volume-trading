// Package interfaces defines contracts for exchange APIs, repositories, and services.
// This enables dependency injection, testability, and support for multiple exchanges.
package interfaces

import (
	"context"

	"github.com/asifr/quant-trading/internal/models"
)

// ExchangeAPI defines the contract for exchange API implementations.
// Any exchange (CoinDCX, Binance, Bybit, etc.) must implement this interface
// to be used with the core trading algorithms.
type ExchangeAPI interface {
	// Market Data
	MarketDataProvider

	// Trading Operations
	TradingOperations

	// Account Operations
	AccountOperations

	// Symbol Conversion
	SymbolConverter
}

// MarketDataProvider defines methods for fetching market data.
type MarketDataProvider interface {
	// GetKlines fetches historical kline/candlestick data.
	// symbol: Trading pair symbol (e.g., "BTCUSDT")
	// interval: Timeframe (e.g., "1m", "5m", "1h", "4h", "1d")
	// limit: Number of candles to fetch
	// excludeDeveloping: If true, excludes the last (developing) candle from results
	GetKlines(ctx context.Context, symbol, interval string, limit int, excludeDeveloping bool) (models.CandleSlice, error)

	// GetKlinesWithEndTime fetches historical kline/candlestick data ending at a specific time.
	// This is useful for loading historical data when scrolling back on charts.
	// symbol: Trading pair symbol (e.g., "BTCUSDT")
	// interval: Timeframe (e.g., "1m", "5m", "1h", "4h", "1d")
	// limit: Number of candles to fetch
	// endTime: Unix timestamp (seconds) for the end of the data range
	GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error)

	// GetTicker fetches the current ticker price for a symbol.
	GetTicker(ctx context.Context, symbol string) (TickerResult, error)

	// GetAllTickers fetches all ticker prices in a single API call.
	// Returns a map of symbol (e.g., "BTCUSDT") to last price.
	GetAllTickers(ctx context.Context) (map[string]float64, error)

	// GetPricePrecision returns the decimal precision for a symbol's price.
	// Used for formatting prices in orders and display.
	GetPricePrecision(symbol string) int
}

// TradingOperations defines methods for order management.
type TradingOperations interface {
	// PlaceOrder places a new order on the exchange.
	// Returns OrderResult with order details on success.
	PlaceOrder(
		ctx context.Context,
		symbol string,
		price float64,
		side string, // "buy" or "sell"
		orderType string, // "limit" or "market"
		quantity float64,
		stopLoss float64,
		takeProfit float64,
		leverage int,
	) (OrderResult, error)

	// CreatePositionTPSL creates or updates take profit and stop loss for an existing position.
	// positionID: The position ID to set TP/SL for
	// pair: The trading pair for price precision lookup (e.g., "B-PENGU_USDT")
	// takeProfit: Take profit trigger price (0 to skip)
	// stopLoss: Stop loss trigger price (0 to skip)
	CreatePositionTPSL(
		ctx context.Context,
		positionID string,
		pair string,
		takeProfit float64,
		stopLoss float64,
	) (*TPSLResult, error)

	// GetFuturesOrders fetches futures orders for a given status/side.
	// status: Order status filter (e.g., "open", "filled", "cancelled")
	// side: Order side filter ("buy" or "sell")
	// page: Page number for pagination
	// size: Number of orders per page
	GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]FuturesOrder, error)

	// CancelFuturesOrder cancels a futures order by ID.
	CancelFuturesOrder(ctx context.Context, orderID string) error

	// ExitPosition closes an open position by position ID.
	// This is cleaner than placing an opposite order.
	ExitPosition(ctx context.Context, positionID string) error

	// PartialClosePosition closes a portion of an open position.
	// positionID: The position ID to partially close
	// symbol: Trading symbol (e.g., "BTCUSDT")
	// side: Position side ("long" or "short")
	// quantity: Amount to close
	// Returns error if partial close fails.
	PartialClosePosition(ctx context.Context, positionID, symbol, side string, quantity float64) error
}

// AccountOperations defines methods for account management.
type AccountOperations interface {
	// GetOpenPositions returns all open positions.
	GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error)

	// GetFuturesWallets retrieves futures wallet balances.
	GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error)

	// GetAvailableBalance returns the available USDT balance for trading.
	GetAvailableBalance(ctx context.Context) (float64, error)

	// GetCrossMarginDetails returns cross margin account details including equity and margin.
	GetCrossMarginDetails(ctx context.Context) (map[string]interface{}, error)
}

// InstrumentDataProvider defines methods for fetching instrument/market details.
type InstrumentDataProvider interface {
	// GetInstrumentData fetches market instrument details for a symbol.
	// Returns details like price increment, quantity limits, fees, etc.
	GetInstrumentData(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error)
}

// SymbolConverter defines methods for symbol format conversion.
// Different exchanges use different symbol formats (e.g., "BTCUSDT" vs "BTC_USDT" vs "B-BTC_USDT").
type SymbolConverter interface {
	// ConvertSymbolToPair converts standard symbol format to exchange-specific pair format.
	// e.g., "BTCUSDT" -> "B-BTC_USDT" (CoinDCX futures)
	ConvertSymbolToPair(symbol string) string

	// ConvertPairToSymbol converts exchange-specific pair format back to standard symbol format.
	// e.g., "B-BTC_USDT" -> "BTCUSDT"
	ConvertPairToSymbol(pair string) string
}

// TickerResult defines the interface for ticker data.
type TickerResult interface {
	GetLastPrice() float64
}

// OrderResult defines the interface for order placement results.
type OrderResult interface {
	GetOrderID() string
	GetSymbol() string
	GetPrice() float64
	GetQuantity() float64
	GetSide() string
	GetStatus() string
	GetRaw() interface{}
}

// FuturesOrder defines the interface for futures order data.
type FuturesOrder interface {
	GetID() string
	GetPair() string
	GetSide() string
	GetStatus() string
	GetOrderType() string
	GetCreatedAt() interface{}
	GetUpdatedAt() interface{}
	GetRaw() map[string]interface{}
}

// TPSLResult holds the result of creating/updating TP/SL for a position.
type TPSLResult struct {
	TakeProfit *TPSLOrderResult `json:"take_profit,omitempty"`
	StopLoss   *TPSLOrderResult `json:"stop_loss,omitempty"`
}

// TPSLOrderResult holds the result of a single TP or SL order creation.
type TPSLOrderResult struct {
	Success   bool        `json:"success"`
	Error     string      `json:"error,omitempty"`
	ID        string      `json:"id,omitempty"`
	Pair      string      `json:"pair,omitempty"`
	Side      string      `json:"side,omitempty"`
	Status    string      `json:"status,omitempty"`
	OrderType string      `json:"order_type,omitempty"`
	Price     float64     `json:"price,omitempty"`
	StopPrice float64     `json:"stop_price,omitempty"`
	Raw       interface{} `json:"raw,omitempty"`
}
