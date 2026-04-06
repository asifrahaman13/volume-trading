package models

import "time"

// Trade represents original trade data stored in Redis for trailing SL calculations.
// Keyed by pair (e.g., "B-BTC_USDT") - only one trade per pair at a time.
type Trade struct {
	Pair                  string    `json:"pair"`
	Symbol                string    `json:"symbol"`
	Exchange              string    `json:"exchange"`
	OrderID               string    `json:"order_id"`
	Side                  string    `json:"side"`
	Direction             string    `json:"direction"`
	Entry                 float64   `json:"entry"`
	Quantity              float64   `json:"quantity"`
	OriginalSL            float64   `json:"original_sl"`
	OriginalTP            float64   `json:"original_tp"`
	OriginalSLDistancePct float64   `json:"original_sl_distance_pct"`
	EntryZoneType         string    `json:"entry_zone_type"`
	ConfirmationType      string    `json:"confirmation_type"`
	CreatedAt             time.Time `json:"created_at"`
}

const (
	TradeStatusOpen   = "open"
	TradeStatusClosed = "closed"
)

const TradesCollection = "trades"
