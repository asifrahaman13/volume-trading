package models

// AllTickersResponse represents the response from the batch ticker endpoint.
type AllTickersResponse struct {
	Timestamp int64                    `json:"ts"`
	Prices    map[string]TickerPriceRT `json:"prices"`
}

// TickerPriceRT represents a single ticker from the batch endpoint.
type TickerPriceRT struct {
	LastPrice      float64 `json:"ls"`  // Last price
	High           float64 `json:"h"`   // 24h high
	Low            float64 `json:"l"`   // 24h low
	Volume         float64 `json:"v"`   // 24h volume
	PriceChangePct float64 `json:"pc"`  // Price change percent
	MarkPrice      float64 `json:"mp"`  // Mark price
	FundingRate    float64 `json:"fr"`  // Funding rate
	Market         string  `json:"mkt"` // Market symbol
}
