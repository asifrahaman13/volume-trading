package models

// InstrumentData represents the market instrument details from an exchange.
type InstrumentData struct {
	SettleCurrencyShortName        string             `json:"settle_currency_short_name"`
	QuoteCurrencyShortName         string             `json:"quote_currency_short_name"`
	PositionCurrencyShortName      string             `json:"position_currency_short_name"`
	UnderlyingCurrencyShortName    string             `json:"underlying_currency_short_name"`
	Status                         string             `json:"status"`
	Pair                           string             `json:"pair"`
	Kind                           string             `json:"kind"`
	Settlement                     string             `json:"settlement"`
	MaxLeverageLong                float64            `json:"max_leverage_long"`
	MaxLeverageShort               float64            `json:"max_leverage_short"`
	UnitContractValue              float64            `json:"unit_contract_value"`
	PriceIncrement                 float64            `json:"price_increment"`
	QuantityIncrement              float64            `json:"quantity_increment"`
	MinTradeSize                   float64            `json:"min_trade_size"`
	MinPrice                       float64            `json:"min_price"`
	MaxPrice                       float64            `json:"max_price"`
	MinQuantity                    float64            `json:"min_quantity"`
	MaxQuantity                    float64            `json:"max_quantity"`
	MinNotional                    float64            `json:"min_notional"`
	MakerFee                       float64            `json:"maker_fee"`
	TakerFee                       float64            `json:"taker_fee"`
	SafetyPercentage               float64            `json:"safety_percentage"`
	QuantoToSettleMultiplier       float64            `json:"quanto_to_settle_multiplier"`
	IsInverse                      bool               `json:"is_inverse"`
	IsQuanto                       bool               `json:"is_quanto"`
	AllowPostOnly                  bool               `json:"allow_post_only"`
	AllowHidden                    bool               `json:"allow_hidden"`
	MaxMarketOrderQuantity         float64            `json:"max_market_order_quantity"`
	FundingFrequency               int                `json:"funding_frequency"`
	MaxNotional                    float64            `json:"max_notional"`
	ExpiryTime                     int64              `json:"expiry_time"`
	ExitOnly                       bool               `json:"exit_only"`
	MultiplierUp                   float64            `json:"multiplier_up"`
	MultiplierDown                 float64            `json:"multiplier_down"`
	LiquidationFee                 float64            `json:"liquidation_fee"`
	TimeInForceOptions             []string           `json:"time_in_force_options"`
	OrderTypes                     []string           `json:"order_types"`
	DynamicPositionLeverageDetails map[string]int64   `json:"dynamic_position_leverage_details"`
	DynamicSafetyMarginDetails     map[string]float64 `json:"dynamic_safety_margin_details"`
	MarginCurrencyShortName        string             `json:"margin_currency_short_name"`
}

// InstrumentDataWrapper wraps instrument data with symbol for storage/retrieval.
type InstrumentDataWrapper struct {
	Instrument InstrumentData `json:"instrument"`
	Symbol     string         `json:"symbol"`
}
