package models

import "time"

// CandlestickResponse represents the response from the candlestick API.
type CandlestickResponse struct {
	Status string            `json:"s"`
	Data   []CandlestickData `json:"data"`
}

// CandlestickData represents a single candlestick from the API.
type CandlestickData struct {
	Time   int64   `json:"time"`
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
}

// RetryConfig holds configuration for retry behavior.
type RetryConfig struct {
	MaxRetries     int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	BackoffFactor  float64
}

// TickerData represents ticker information.
type TickerData struct {
	LastPrice float64 `json:"last_price"`
}

// GetLastPrice implements interfaces.TickerResult.
func (t *TickerData) GetLastPrice() float64 {
	return t.LastPrice
}

// OrderResult represents the result of placing an order.
type OrderResult struct {
	OrderID  string      `json:"order_id"`
	Symbol   string      `json:"symbol"`
	Price    float64     `json:"price"`
	Quantity float64     `json:"quantity"`
	Side     string      `json:"side"`
	Status   string      `json:"status"`
	Raw      interface{} `json:"-"`
}

// GetOrderID implements interfaces.OrderResult.
func (o *OrderResult) GetOrderID() string { return o.OrderID }

// GetSymbol implements interfaces.OrderResult.
func (o *OrderResult) GetSymbol() string { return o.Symbol }

// GetPrice implements interfaces.OrderResult.
func (o *OrderResult) GetPrice() float64 { return o.Price }

// GetQuantity implements interfaces.OrderResult.
func (o *OrderResult) GetQuantity() float64 { return o.Quantity }

// GetSide implements interfaces.OrderResult.
func (o *OrderResult) GetSide() string { return o.Side }

// GetStatus implements interfaces.OrderResult.
func (o *OrderResult) GetStatus() string { return o.Status }

// GetRaw implements interfaces.OrderResult.
func (o *OrderResult) GetRaw() interface{} { return o.Raw }

// FuturesOrder represents a futures order returned by the exchange.
type FuturesOrder struct {
	ID        string                 `json:"id"`
	Pair      string                 `json:"pair"`
	Side      string                 `json:"side"`
	Status    string                 `json:"status"`
	OrderType string                 `json:"order_type"`
	CreatedAt time.Time              `json:"-"`
	UpdatedAt time.Time              `json:"-"`
	Raw       map[string]interface{} `json:"-"`
}

// GetID implements interfaces.FuturesOrder.
func (o FuturesOrder) GetID() string { return o.ID }

// GetPair implements interfaces.FuturesOrder.
func (o FuturesOrder) GetPair() string { return o.Pair }

// GetSide implements interfaces.FuturesOrder.
func (o FuturesOrder) GetSide() string { return o.Side }

// GetStatus implements interfaces.FuturesOrder.
func (o FuturesOrder) GetStatus() string { return o.Status }

// GetOrderType implements interfaces.FuturesOrder.
func (o FuturesOrder) GetOrderType() string { return o.OrderType }

// GetCreatedAt implements interfaces.FuturesOrder.
func (o FuturesOrder) GetCreatedAt() interface{} { return o.CreatedAt }

// GetUpdatedAt implements interfaces.FuturesOrder.
func (o FuturesOrder) GetUpdatedAt() interface{} { return o.UpdatedAt }

// GetRaw implements interfaces.FuturesOrder.
func (o FuturesOrder) GetRaw() map[string]interface{} { return o.Raw }

// CrossMarginDetails represents the response from the cross margin details API.
type CrossMarginDetails struct {
	PnL                              float64 `json:"pnl"`
	MaintenanceMargin                float64 `json:"maintenance_margin"`
	AvailableWalletBalance           float64 `json:"available_wallet_balance"`
	TotalWalletBalance               float64 `json:"total_wallet_balance"`
	TotalInitialMargin               float64 `json:"total_initial_margin"`
	TotalInitialMarginIsolated       float64 `json:"total_initial_margin_isolated"`
	TotalInitialMarginCrossed        float64 `json:"total_initial_margin_crossed"`
	TotalOpenOrderInitialMarginCross float64 `json:"total_open_order_initial_margin_crossed"`
	AvailableBalanceCross            float64 `json:"available_balance_cross"`
	AvailableBalanceIsolated         float64 `json:"available_balance_isolated"`
	MarginRatioCross                 float64 `json:"margin_ratio_cross"`
	WithdrawableBalance              float64 `json:"withdrawable_balance"`
	TotalAccountEquity               float64 `json:"total_account_equity"`
	UpdatedAt                        int64   `json:"updated_at"`
}
