package dto

// LiquidationZone represents a zone for chart display.
// @Description Liquidation zone with price levels and metadata
type LiquidationZone struct {
	Price  float64 `json:"price" example:"45000.50"`
	Low    float64 `json:"low,omitempty" example:"44800.00"`
	High   float64 `json:"high,omitempty" example:"45200.00"`
	Side   string  `json:"side" example:"buy" enums:"buy,sell"`
	Type   string  `json:"type" example:"support"`
	Origin string  `json:"origin,omitempty" example:"OTE"`
}

// ChartCandle represents a candlestick for chart display.
// @Description OHLCV candlestick data for charting
type ChartCandle struct {
	Time   int64   `json:"time" example:"1710000000"`
	Open   float64 `json:"open" example:"45000.00"`
	High   float64 `json:"high" example:"45500.00"`
	Low    float64 `json:"low" example:"44800.00"`
	Close  float64 `json:"close" example:"45200.00"`
	Volume float64 `json:"volume" example:"1234.56"`
}

// PrecisionResponse represents the precision response for a symbol.
// @Description Price precision information for a trading symbol
type PrecisionResponse struct {
	Symbol    string `json:"symbol" example:"BTCUSDT"`
	Precision int    `json:"precision" example:"2"`
}
