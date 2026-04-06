// Package exchange provides exchange API integrations.
package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog/log"
)

// Compile-time interface verification.
// This ensures CoinDCXAPI implements the ExchangeAPI interface.
var _ interfaces.ExchangeAPI = (*CoinDCXAPIAdapter)(nil)

// CoinDCXAPI is the CoinDCX API client.
type CoinDCXAPI struct {
	apiKey     string
	apiSecret  string
	baseURL    string
	logger     *logger.Logger
	useFutures bool
	client     *http.Client
	marketInfo *marketDetailsCache
}

// HTTPClientConfig holds HTTP client configuration.
type HTTPClientConfig struct {
	MaxIdleConns        int
	MaxIdleConnsPerHost int
	MaxConnsPerHost     int
	IdleConnTimeoutSecs int
	RequestTimeoutSecs  int
}

// DefaultHTTPClientConfig returns default HTTP client configuration.
func DefaultHTTPClientConfig() HTTPClientConfig {
	return HTTPClientConfig{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		MaxConnsPerHost:     0, // 0 means unlimited
		IdleConnTimeoutSecs: 90,
		RequestTimeoutSecs:  90,
	}
}

// NewCoinDCXAPI creates a new CoinDCX API client with default HTTP settings.
func NewCoinDCXAPI(apiKey, apiSecret, baseURL string, log *logger.Logger, useFutures bool) *CoinDCXAPI {
	return NewCoinDCXAPIWithConfig(apiKey, apiSecret, baseURL, log, useFutures, DefaultHTTPClientConfig())
}

// NewCoinDCXAPIWithConfig creates a new CoinDCX API client with custom HTTP settings.
func NewCoinDCXAPIWithConfig(apiKey, apiSecret, baseURL string, log *logger.Logger, useFutures bool, httpCfg HTTPClientConfig) *CoinDCXAPI {
	transport := &http.Transport{
		MaxIdleConns:        httpCfg.MaxIdleConns,
		MaxIdleConnsPerHost: httpCfg.MaxIdleConnsPerHost,
		MaxConnsPerHost:     httpCfg.MaxConnsPerHost,
		IdleConnTimeout:     time.Duration(httpCfg.IdleConnTimeoutSecs) * time.Second,
		DisableCompression:  false,
	}

	return &CoinDCXAPI{
		apiKey:     apiKey,
		apiSecret:  apiSecret,
		baseURL:    strings.TrimSuffix(baseURL, "/"),
		logger:     log,
		useFutures: useFutures,
		client: &http.Client{
			Timeout:   time.Duration(httpCfg.RequestTimeoutSecs) * time.Second,
			Transport: transport,
		},
		marketInfo: newMarketDetailsCache(log),
	}
}

// ConvertSymbolToPair converts symbol format (e.g., 'BTCUSDT') to CoinDCX pair format.
// For futures: B-BTC_USDT, for spot: KC-BTC_USDT
func (api *CoinDCXAPI) ConvertSymbolToPair(symbol string) string {
	// If already in pair format, return as-is
	if strings.HasPrefix(symbol, "KC-") || strings.HasPrefix(symbol, "B-") || strings.HasPrefix(symbol, "I-") {
		return symbol
	}

	// For futures trading with USDT pairs
	if api.useFutures && strings.HasSuffix(symbol, "USDT") {
		base := strings.TrimSuffix(symbol, "USDT")
		return fmt.Sprintf("B-%s_USDT", base)
	}

	// For spot trading
	if strings.HasSuffix(symbol, "USDT") {
		base := strings.TrimSuffix(symbol, "USDT")
		return fmt.Sprintf("KC-%s_USDT", base)
	}

	return symbol
}

// ConvertPairToSymbol converts pair format back to symbol format.
func (api *CoinDCXAPI) ConvertPairToSymbol(pair string) string {
	// Remove prefix
	remaining := pair
	if strings.HasPrefix(pair, "B-") {
		remaining = pair[2:]
	} else if strings.HasPrefix(pair, "KC-") {
		remaining = pair[3:]
	} else if strings.HasPrefix(pair, "I-") {
		remaining = pair[2:]
	}

	// Replace "_USDT" with "USDT"
	if strings.HasSuffix(remaining, "_USDT") {
		return strings.TrimSuffix(remaining, "_USDT") + "USDT"
	}

	return remaining
}

// CandlestickResponse represents the API response for candlesticks.
// Alias to models.CandlestickResponse for backward compatibility.
type CandlestickResponse = models.CandlestickResponse

// CandlestickData represents a single candlestick from the API.
// Alias to models.CandlestickData for backward compatibility.
type CandlestickData = models.CandlestickData

func parseCandleTime(t int64) time.Time {
	// Python implementation treats candlesticks "time" as milliseconds:
	// pd.to_datetime(df["time"], unit="ms")
	//
	// CoinDCX sometimes returns ms; guard to support both.
	if t > 1_000_000_000_000 { // ~2001-09-09 in ms
		return time.UnixMilli(t)
	}
	return time.Unix(t, 0)
}

// RetryConfig holds configuration for retry behavior.
// Alias to models.RetryConfig for backward compatibility.
type RetryConfig = models.RetryConfig

// DefaultRetryConfig returns the default retry configuration.
func DefaultRetryConfig() models.RetryConfig {
	return models.RetryConfig{
		MaxRetries:     3,
		InitialBackoff: 100 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		BackoffFactor:  2.0,
	}
}

// withRetry executes a function with retry logic and exponential backoff.
func withRetry[T any](ctx context.Context, cfg models.RetryConfig, operation func() (T, error)) (T, error) {
	var zero T
	var lastErr error
	backoff := cfg.InitialBackoff

	for attempt := 0; attempt < cfg.MaxRetries; attempt++ {
		// Check context before each attempt (including the first)
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		default:
		}

		if attempt > 0 {
			select {
			case <-ctx.Done():
				return zero, ctx.Err()
			case <-time.After(backoff):
			}
			// Increase backoff for next attempt
			backoff = time.Duration(float64(backoff) * cfg.BackoffFactor)
			if backoff > cfg.MaxBackoff {
				backoff = cfg.MaxBackoff
			}
		}

		result, err := operation()
		if err == nil {
			return result, nil
		}
		lastErr = err
	}

	return zero, fmt.Errorf("after %d retries: %w", cfg.MaxRetries, lastErr)
}

// GetKlines fetches historical kline/candlestick data with retry logic.
// Uses public.coindcx.com/market_data/candlesticks endpoint.
// If excludeDeveloping is true, the last (developing) candle is excluded from results.
func (api *CoinDCXAPI) GetKlines(ctx context.Context, symbol, interval string, limit int, excludeDeveloping bool) (models.CandleSlice, error) {
	// Fetch one extra candle if we need to exclude the developing one
	fetchLimit := limit
	if excludeDeveloping {
		fetchLimit = limit + 1
	}

	candles, err := withRetry(ctx, DefaultRetryConfig(), func() (models.CandleSlice, error) {
		return api.getKlinesOnce(ctx, symbol, interval, fetchLimit)
	})
	if err != nil {
		return nil, err
	}

	// Exclude the developing (last) candle if requested
	if excludeDeveloping && len(candles) > 1 {
		candles = candles[:len(candles)-1]
	}

	return candles, nil
}

// getKlinesOnce performs a single attempt to fetch kline data.
func (api *CoinDCXAPI) getKlinesOnce(ctx context.Context, symbol, interval string, limit int) (models.CandleSlice, error) {
	reqStart := time.Now()
	pair := api.ConvertSymbolToPair(symbol)

	// Convert interval to CoinDCX resolution format
	resolutionMap := map[string]string{
		"1m": "1", "5m": "5", "15m": "15", "30m": "30",
		"1h": "60", "2h": "120", "4h": "240", "1d": "1D", "1w": "1W",
	}

	resolution, ok := resolutionMap[interval]
	if !ok {
		resolution = "1"
	}

	// Calculate time range
	endTime := time.Now().Unix()
	intervalMinutes := map[string]int{
		"1m": 1, "5m": 5, "15m": 15, "30m": 30,
		"1h": 60, "2h": 120, "4h": 240, "1d": 1440, "1w": 10080,
	}
	minutes := intervalMinutes[interval]
	if minutes == 0 {
		minutes = 1
	}
	startTime := endTime - int64(limit*minutes*60)

	url := fmt.Sprintf("https://public.coindcx.com/market_data/candlesticks?pair=%s&from=%d&to=%d&resolution=%s&pcode=f",
		pair, startTime, endTime, resolution)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := api.client.Do(req)
	elapsed := time.Since(reqStart)

	// Log slow requests (> 2.5 seconds)
	if elapsed > 2500*time.Millisecond {
		log.Warn().
			Str("symbol", symbol).
			Str("interval", interval).
			Int("limit", limit).
			Int64("elapsed_ms", elapsed.Milliseconds()).
			Msg("⚠️ SLOW API: GetKlines")
	}

	if err != nil {
		return nil, fmt.Errorf("request failed (took %dms): %w", elapsed.Milliseconds(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d (took %dms)", resp.StatusCode, elapsed.Milliseconds())
	}

	var response CandlestickResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if response.Status != "ok" {
		return nil, fmt.Errorf("API returned error status: %s", response.Status)
	}

	if len(response.Data) == 0 {
		return nil, fmt.Errorf("empty data in response")
	}

	candles := make(models.CandleSlice, len(response.Data))
	for i, k := range response.Data {
		candles[i] = models.Candle{
			Timestamp: parseCandleTime(k.Time),
			Open:      k.Open,
			High:      k.High,
			Low:       k.Low,
			Close:     k.Close,
			Volume:    k.Volume,
		}
	}

	sort.Slice(candles, func(i, j int) bool {
		return candles[i].Timestamp.Before(candles[j].Timestamp)
	})

	return candles, nil
}

// GetKlinesWithEndTime fetches historical kline/candlestick data ending at a specific time.
// This is useful for loading historical data when scrolling back on charts.
func (api *CoinDCXAPI) GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() (models.CandleSlice, error) {
		return api.getKlinesWithEndTimeOnce(ctx, symbol, interval, limit, endTime)
	})
}

// getKlinesWithEndTimeOnce performs a single attempt to fetch kline data ending at a specific time.
func (api *CoinDCXAPI) getKlinesWithEndTimeOnce(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error) {
	reqStart := time.Now()
	pair := api.ConvertSymbolToPair(symbol)

	// Convert interval to CoinDCX resolution format
	resolutionMap := map[string]string{
		"1m": "1", "5m": "5", "15m": "15", "30m": "30",
		"1h": "60", "2h": "120", "4h": "240", "1d": "1D", "1w": "1W",
	}

	resolution, ok := resolutionMap[interval]
	if !ok {
		resolution = "1"
	}

	// Calculate start time based on limit and interval
	intervalMinutes := map[string]int{
		"1m": 1, "5m": 5, "15m": 15, "30m": 30,
		"1h": 60, "2h": 120, "4h": 240, "1d": 1440, "1w": 10080,
	}
	minutes := intervalMinutes[interval]
	if minutes == 0 {
		minutes = 1
	}
	startTime := endTime - int64(limit*minutes*60)

	url := fmt.Sprintf("https://public.coindcx.com/market_data/candlesticks?pair=%s&from=%d&to=%d&resolution=%s&pcode=f",
		pair, startTime, endTime, resolution)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := api.client.Do(req)
	elapsed := time.Since(reqStart)

	if elapsed > 2500*time.Millisecond {
		log.Warn().
			Str("symbol", symbol).
			Str("interval", interval).
			Int("limit", limit).
			Int64("end_time", endTime).
			Int64("elapsed_ms", elapsed.Milliseconds()).
			Msg("⚠️ SLOW API: GetKlinesWithEndTime")
	}

	if err != nil {
		return nil, fmt.Errorf("request failed (took %dms): %w", elapsed.Milliseconds(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d (took %dms)", resp.StatusCode, elapsed.Milliseconds())
	}

	var response CandlestickResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if response.Status != "ok" {
		return nil, fmt.Errorf("API returned error status: %s", response.Status)
	}

	if len(response.Data) == 0 {
		return models.CandleSlice{}, nil // Return empty slice, not error - no more history
	}

	candles := make(models.CandleSlice, len(response.Data))
	for i, k := range response.Data {
		candles[i] = models.Candle{
			Timestamp: parseCandleTime(k.Time),
			Open:      k.Open,
			High:      k.High,
			Low:       k.Low,
			Close:     k.Close,
			Volume:    k.Volume,
		}
	}

	sort.Slice(candles, func(i, j int) bool {
		return candles[i].Timestamp.Before(candles[j].Timestamp)
	})

	return candles, nil
}

// TickerData represents ticker information.
// Alias to models.TickerData for backward compatibility.
type TickerData = models.TickerData

// GetTicker fetches the current ticker price for a symbol with retry logic.
func (api *CoinDCXAPI) GetTicker(ctx context.Context, symbol string) (*models.TickerData, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() (*models.TickerData, error) {
		return api.getTickerOnce(ctx, symbol)
	})
}

// getTickerOnce performs a single attempt to fetch ticker data.
func (api *CoinDCXAPI) getTickerOnce(ctx context.Context, symbol string) (*models.TickerData, error) {
	pair := api.ConvertSymbolToPair(symbol)
	url := fmt.Sprintf("%s/exchange/v1/derivatives/futures/data/trades?pair=%s", api.baseURL, pair)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("trades API returned status %d", resp.StatusCode)
	}

	var trades []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&trades); err != nil {
		return nil, fmt.Errorf("failed to parse trades response: %w", err)
	}
	if len(trades) == 0 {
		return nil, fmt.Errorf("empty trades response")
	}

	latest := trades[len(trades)-1]
	priceVal, ok := latest["price"]
	if !ok {
		return nil, fmt.Errorf("no price field in latest trade")
	}

	var price float64
	switch v := priceVal.(type) {
	case float64:
		price = v
	case string:
		p, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid price string %q: %w", v, err)
		}
		price = p
	default:
		return nil, fmt.Errorf("unexpected price type %T", priceVal)
	}

	if price <= 0 {
		return nil, fmt.Errorf("invalid price %f", price)
	}

	return &models.TickerData{LastPrice: price}, nil
}

// GetAllTickers fetches all futures ticker prices in a single API call.
// Returns a map of symbol (e.g., "BTCUSDT") to last price.
func (api *CoinDCXAPI) GetAllTickers(ctx context.Context) (map[string]float64, error) {
	url := "https://public.coindcx.com/market_data/v3/current_prices/futures/rt"

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("batch ticker API returned status %d", resp.StatusCode)
	}

	var response models.AllTickersResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	// Convert to simple symbol -> price map
	// CoinDCX uses "B-BTC_USDT" format, convert to "BTCUSDT"
	prices := make(map[string]float64, len(response.Prices))
	for pair, ticker := range response.Prices {
		if ticker.LastPrice <= 0 {
			continue
		}
		// Convert "B-BTC_USDT" to "BTCUSDT"
		symbol := api.ConvertPairToSymbol(pair)
		prices[symbol] = ticker.LastPrice
	}

	return prices, nil
}

// OrderResult represents the result of placing an order.
// Alias to models.OrderResult for backward compatibility.
type OrderResult = models.OrderResult

// FuturesOrder represents a futures order returned by CoinDCX.
// Alias to models.FuturesOrder for backward compatibility.
type FuturesOrder = models.FuturesOrder

func parseMillisField(v interface{}) (time.Time, bool) {
	switch x := v.(type) {
	case float64:
		return time.UnixMilli(int64(x)), true
	case int64:
		return time.UnixMilli(x), true
	case int:
		return time.UnixMilli(int64(x)), true
	case string:
		if i, err := strconv.ParseInt(x, 10, 64); err == nil {
			// API uses ms epoch
			return time.UnixMilli(i), true
		}
	}
	return time.Time{}, false
}

// GetFuturesOrders fetches futures orders for a given status/side with retry logic.
func (api *CoinDCXAPI) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]FuturesOrder, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() ([]FuturesOrder, error) {
		return api.getFuturesOrdersOnce(ctx, status, side, page, size)
	})
}

// getFuturesOrdersOnce performs a single attempt to fetch futures orders.
func (api *CoinDCXAPI) getFuturesOrdersOnce(ctx context.Context, status, side string, page, size int) ([]FuturesOrder, error) {
	body := map[string]interface{}{
		"status":                     "open",
		"side":                       strings.ToLower(side),
		"page":                       strconv.Itoa(page),
		"size":                       strconv.Itoa(size),
		"margin_currency_short_name": []string{"USDT"},
	}
	if status != "" {
		body["status"] = status
	}
	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/orders", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(bodyBytes))
		return nil, fmt.Errorf("get_orders status %d: %s", resp.StatusCode, msg)
	}

	var rawArr []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&rawArr); err != nil {
		return nil, fmt.Errorf("parse get_orders response: %w", err)
	}

	out := make([]FuturesOrder, 0, len(rawArr))
	for _, r := range rawArr {
		o := FuturesOrder{
			Raw: r,
		}
		if id, ok := r["id"].(string); ok {
			o.ID = id
		}
		if pair, ok := r["pair"].(string); ok {
			o.Pair = pair
		}
		if s, ok := r["side"].(string); ok {
			o.Side = strings.ToLower(s)
		}
		if s, ok := r["status"].(string); ok {
			o.Status = strings.ToLower(s)
		}
		if s, ok := r["order_type"].(string); ok {
			o.OrderType = strings.ToLower(s)
		}
		if t, ok := parseMillisField(r["created_at"]); ok {
			o.CreatedAt = t
		}
		if t, ok := parseMillisField(r["updated_at"]); ok {
			o.UpdatedAt = t
		}
		out = append(out, o)
	}
	return out, nil
}

// CancelFuturesOrder cancels a futures order by id with retry logic.
func (api *CoinDCXAPI) CancelFuturesOrder(ctx context.Context, id string) error {
	_, err := withRetry(ctx, DefaultRetryConfig(), func() (struct{}, error) {
		return struct{}{}, api.cancelFuturesOrderOnce(ctx, id)
	})
	return err
}

// cancelFuturesOrderOnce performs a single attempt to cancel a futures order.
func (api *CoinDCXAPI) cancelFuturesOrderOnce(ctx context.Context, id string) error {
	body := map[string]interface{}{
		"id": id,
	}
	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/orders/cancel", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(bodyBytes))
		return fmt.Errorf("cancel_order status %d: %s", resp.StatusCode, msg)
	}
	return nil
}

// ExitPosition closes an open position by position ID with retry logic.
func (api *CoinDCXAPI) ExitPosition(ctx context.Context, positionID string) error {
	_, err := withRetry(ctx, DefaultRetryConfig(), func() (struct{}, error) {
		return struct{}{}, api.exitPositionOnce(ctx, positionID)
	})
	return err
}

// PartialClosePosition closes a portion of an open position by placing an opposite market order.
// For long positions: place a sell market order
// For short positions: place a buy market order
func (api *CoinDCXAPI) PartialClosePosition(ctx context.Context, positionID, symbol, side string, quantity float64) error {
	// Determine opposite side for closing
	closeSide := "sell"
	if strings.ToLower(side) == "short" {
		closeSide = "buy"
	}

	// Place a market order to reduce position
	// Note: CoinDCX doesn't have explicit reduce_only, but placing opposite side reduces position
	result, err := api.PlaceOrder(ctx, symbol, 0, closeSide, "market", quantity, 0, 0, 1)
	if err != nil {
		return fmt.Errorf("partial close failed: %w", err)
	}

	api.logger.Info().
		Str("position_id", positionID).
		Str("symbol", symbol).
		Str("side", side).
		Str("close_side", closeSide).
		Float64("quantity", quantity).
		Str("order_id", result.OrderID).
		Msg("Partial position close executed")

	return nil
}

// exitPositionOnce performs a single attempt to exit/close a position.
func (api *CoinDCXAPI) exitPositionOnce(ctx context.Context, positionID string) error {
	body := map[string]interface{}{
		"id": positionID,
	}
	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/positions/exit", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(bodyBytes))
		return fmt.Errorf("exit_position status %d: %s", resp.StatusCode, msg)
	}

	api.logger.Info().
		Str("position_id", positionID).
		Msg("Position exit request successful")

	return nil
}

// PlaceOrder places a new order on the exchange with retry logic.
func (api *CoinDCXAPI) PlaceOrder(
	ctx context.Context,
	symbol string,
	price float64,
	side string,
	orderType string,
	quantity float64,
	stopLoss float64,
	takeProfit float64,
	leverage int,
) (*OrderResult, error) {
	pair := api.ConvertSymbolToPair(symbol)

	// Best-effort step/precision rounding (matches Python strategy).
	if api.marketInfo != nil {
		if md, err := api.marketInfo.get(symbol); err == nil {
			qStep := md.Instrument.QuantityIncrement
			if qStep > 0 {
				oldQuantity := quantity
				quantity = roundToStep(quantity, qStep)
				api.logger.Info().
					Str("symbol", symbol).
					Float64("original_quantity", oldQuantity).
					Float64("rounded_quantity", quantity).
					Float64("quantity_step", qStep).
					Msg("Applied quantity rounding")
			}
			pInc := md.Instrument.PriceIncrement
			if pInc > 0 {
				dec := decimalsFromIncrement(pInc)
				price = roundToDecimals(price, dec)
				stopLoss = roundToDecimals(stopLoss, dec)
				takeProfit = roundToDecimals(takeProfit, dec)
			}
		} else {
			api.logger.Warn().
				Str("symbol", symbol).
				Err(err).
				Msg("Failed to get market details for symbol - proceeding with raw values")
		}
	} else {
		api.logger.Warn().
			Str("symbol", symbol).
			Msg("Market info cache is nil - proceeding with raw values")
	}

	apiOrderType := ""
	switch strings.ToLower(orderType) {
	case "limit":
		apiOrderType = "limit_order"
	case "market":
		apiOrderType = "market_order"
	default:
		apiOrderType = strings.ToLower(orderType) + "_order"
	}

	return withRetry(ctx, DefaultRetryConfig(), func() (*OrderResult, error) {
		return api.placeOrderOnce(ctx, symbol, pair, price, side, apiOrderType, quantity, stopLoss, takeProfit, leverage)
	})
}

// placeOrderOnce performs a single attempt to place an order.
func (api *CoinDCXAPI) placeOrderOnce(
	ctx context.Context,
	symbol, pair string,
	price float64,
	side, apiOrderType string,
	quantity, stopLoss, takeProfit float64,
	leverage int,
) (*OrderResult, error) {
	orderObj := map[string]interface{}{
		"side":           strings.ToLower(side),
		"pair":           pair,
		"order_type":     apiOrderType,
		"total_quantity": quantity,
		"leverage":       leverage,
		"notification":   "no_notification",
		"hidden":         false,
		"post_only":      false,
	}

	if leverage == 1 {
		orderObj["margin_currency_short_name"] = "USDT"
	}

	if apiOrderType == "limit_order" {
		orderObj["price"] = strconv.FormatFloat(price, 'f', -1, 64)
		orderObj["stop_price"] = strconv.FormatFloat(price, 'f', -1, 64)
		orderObj["time_in_force"] = "good_till_cancel"
	}

	if stopLoss > 0 {
		orderObj["stop_loss_price"] = stopLoss
	}
	if takeProfit > 0 {
		orderObj["take_profit_price"] = takeProfit
	}

	body := map[string]interface{}{
		"order": orderObj,
	}

	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/orders/create", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(bodyBytes))
		if len(msg) > 2000 {
			msg = msg[:2000] + "...(truncated)"
		}
		if msg == "" {
			return nil, fmt.Errorf("place_order status %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("place_order status %d: %s", resp.StatusCode, msg)
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read place_order response: %w", err)
	}

	var raw interface{}
	if err := json.Unmarshal(bodyBytes, &raw); err != nil {
		return nil, fmt.Errorf("parse place_order response: %w", err)
	}

	orderID := ""
	switch v := raw.(type) {
	case map[string]interface{}:
		if id, ok := v["id"]; ok {
			orderID = fmt.Sprintf("%v", id)
		}
	case []interface{}:
		if len(v) > 0 {
			if first, ok := v[0].(map[string]interface{}); ok {
				if id, ok := first["id"]; ok {
					orderID = fmt.Sprintf("%v", id)
				}
			}
		}
	}

	return &OrderResult{
		OrderID:  orderID,
		Symbol:   symbol,
		Price:    price,
		Quantity: quantity,
		Side:     side,
		Status:   "ok",
		Raw:      raw,
	}, nil
}

// GetOpenPositions returns all open positions with retry logic.
func (api *CoinDCXAPI) GetOpenPositions(ctx context.Context) ([]map[string]interface{}, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() ([]map[string]interface{}, error) {
		return api.getOpenPositionsOnce(ctx)
	})
}

// getOpenPositionsOnce performs a single attempt to fetch open positions.
func (api *CoinDCXAPI) getOpenPositionsOnce(ctx context.Context) ([]map[string]interface{}, error) {
	body := map[string]interface{}{
		"margin_currency_short_name": []string{"USDT"},
	}

	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/positions", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("positions status %d", resp.StatusCode)
	}

	var out []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("parse positions response: %w", err)
	}
	return out, nil
}

// CreatePositionTPSL creates or updates take profit and stop loss for an existing position with retry logic.
// Uses the /exchange/v1/derivatives/futures/positions/create_tpsl endpoint.
func (api *CoinDCXAPI) CreatePositionTPSL(ctx context.Context, positionID string, pair string, takeProfit, stopLoss float64) (*interfaces.TPSLResult, error) {
	if positionID == "" {
		return nil, fmt.Errorf("position ID is required")
	}

	// Apply price precision from market details (same as PlaceOrder)
	if pair != "" && api.marketInfo != nil {
		if md, err := api.marketInfo.get(pair); err == nil {
			pInc := md.Instrument.PriceIncrement
			if pInc > 0 {
				dec := decimalsFromIncrement(pInc)
				takeProfit = roundToDecimals(takeProfit, dec)
				stopLoss = roundToDecimals(stopLoss, dec)
				api.logger.Debug().
					Str("pair", pair).
					Float64("price_increment", pInc).
					Int("decimals", dec).
					Float64("rounded_tp", takeProfit).
					Float64("rounded_sl", stopLoss).
					Msg("Applied price precision from market details")
			}
		} else {
			api.logger.Warn().
				Str("pair", pair).
				Err(err).
				Msg("Could not get market details for pair - proceeding with raw values")
		}
	}

	return withRetry(ctx, DefaultRetryConfig(), func() (*interfaces.TPSLResult, error) {
		return api.createPositionTPSLOnce(ctx, positionID, pair, takeProfit, stopLoss)
	})
}

// createPositionTPSLOnce performs a single attempt to create position TP/SL.
func (api *CoinDCXAPI) createPositionTPSLOnce(ctx context.Context, positionID string, pair string, takeProfit, stopLoss float64) (*interfaces.TPSLResult, error) {
	body := map[string]interface{}{
		"timestamp": time.Now().UnixMilli(),
		"id":        positionID,
	}

	if takeProfit > 0 {
		body["take_profit"] = map[string]interface{}{
			"stop_price": strconv.FormatFloat(takeProfit, 'f', -1, 64),
			"order_type": "take_profit_market",
		}
	}

	if stopLoss > 0 {
		body["stop_loss"] = map[string]interface{}{
			"stop_price": strconv.FormatFloat(stopLoss, 'f', -1, 64),
			"order_type": "stop_market",
		}
	}

	api.logger.Debug().
		Str("position_id", positionID).
		Str("pair", pair).
		Float64("take_profit", takeProfit).
		Float64("stop_loss", stopLoss).
		Msg("Creating position TP/SL")

	resp, _, err := api.doAuthedJSON(ctx, "POST", "/exchange/v1/derivatives/futures/positions/create_tpsl", body)
	if err != nil {
		return nil, fmt.Errorf("create_tpsl request failed: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read create_tpsl response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(bodyBytes))
		if len(msg) > 500 {
			msg = msg[:500] + "...(truncated)"
		}
		return nil, fmt.Errorf("create_tpsl status %d: %s", resp.StatusCode, msg)
	}

	var rawResp map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &rawResp); err != nil {
		return nil, fmt.Errorf("parse create_tpsl response: %w", err)
	}

	result := &interfaces.TPSLResult{}

	if tpData, ok := rawResp["take_profit"].(map[string]interface{}); ok {
		tpResult := &interfaces.TPSLOrderResult{Raw: tpData}
		if success, ok := tpData["success"].(bool); ok && !success {
			tpResult.Success = false
			if errMsg, ok := tpData["error"].(string); ok {
				tpResult.Error = errMsg
			}
		} else {
			tpResult.Success = true
			if id, ok := tpData["id"].(string); ok {
				tpResult.ID = id
			}
			if p, ok := tpData["pair"].(string); ok {
				tpResult.Pair = p
			}
			if side, ok := tpData["side"].(string); ok {
				tpResult.Side = side
			}
			if status, ok := tpData["status"].(string); ok {
				tpResult.Status = status
			}
			if orderType, ok := tpData["order_type"].(string); ok {
				tpResult.OrderType = orderType
			}
			if price, ok := tpData["price"].(float64); ok {
				tpResult.Price = price
			}
			if stopPrice, ok := tpData["stop_price"].(float64); ok {
				tpResult.StopPrice = stopPrice
			}
		}
		result.TakeProfit = tpResult
	}

	if slData, ok := rawResp["stop_loss"].(map[string]interface{}); ok {
		slResult := &interfaces.TPSLOrderResult{Raw: slData}
		if success, ok := slData["success"].(bool); ok && !success {
			slResult.Success = false
			if errMsg, ok := slData["error"].(string); ok {
				slResult.Error = errMsg
			}
		} else {
			slResult.Success = true
			if id, ok := slData["id"].(string); ok {
				slResult.ID = id
			}
			if p, ok := slData["pair"].(string); ok {
				slResult.Pair = p
			}
			if side, ok := slData["side"].(string); ok {
				slResult.Side = side
			}
			if status, ok := slData["status"].(string); ok {
				slResult.Status = status
			}
			if orderType, ok := slData["order_type"].(string); ok {
				slResult.OrderType = orderType
			}
			if price, ok := slData["price"].(float64); ok {
				slResult.Price = price
			}
			if stopPrice, ok := slData["stop_price"].(float64); ok {
				slResult.StopPrice = stopPrice
			}
		}
		result.StopLoss = slResult
	}

	api.logger.Info().
		Str("position_id", positionID).
		Interface("result", result).
		Msg("TP/SL created")

	return result, nil
}

// GetFuturesWallets retrieves futures wallet balances with retry logic.
func (api *CoinDCXAPI) GetFuturesWallets(ctx context.Context) ([]map[string]interface{}, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() ([]map[string]interface{}, error) {
		return api.getFuturesWalletsOnce(ctx)
	})
}

// getFuturesWalletsOnce performs a single attempt to fetch futures wallets.
func (api *CoinDCXAPI) getFuturesWalletsOnce(ctx context.Context) ([]map[string]interface{}, error) {
	body := map[string]interface{}{
		"timestamp": time.Now().UnixMilli(),
		"stage":     "all",
		"page":      "1",
		"size":      "10",
	}

	resp, _, err := api.doAuthedJSON(ctx, "GET", "/exchange/v1/derivatives/futures/wallets", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wallets status %d", resp.StatusCode)
	}

	var out []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("parse wallets response: %w", err)
	}
	return out, nil
}

// GetCrossMarginDetails retrieves cross margin account details including available balance.
func (api *CoinDCXAPI) GetCrossMarginDetails(ctx context.Context) (*models.CrossMarginDetails, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() (*models.CrossMarginDetails, error) {
		return api.getCrossMarginDetailsOnce(ctx)
	})
}

// getCrossMarginDetailsOnce performs a single attempt to fetch cross margin details.
func (api *CoinDCXAPI) getCrossMarginDetailsOnce(ctx context.Context) (*models.CrossMarginDetails, error) {
	body := map[string]interface{}{
		"timestamp": time.Now().UnixMilli(),
	}

	resp, _, err := api.doAuthedJSON(ctx, "GET", "/exchange/v1/derivatives/futures/positions/cross_margin_details", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cross margin details status %d", resp.StatusCode)
	}

	var details models.CrossMarginDetails
	if err := json.NewDecoder(resp.Body).Decode(&details); err != nil {
		return nil, fmt.Errorf("parse cross margin details response: %w", err)
	}
	return &details, nil
}

// GetAvailableBalance returns the available USDT balance for trading in cross margin mode.
func (api *CoinDCXAPI) GetAvailableBalance(ctx context.Context) (float64, error) {
	details, err := api.GetCrossMarginDetails(ctx)
	if err != nil {
		return 0, fmt.Errorf("get cross margin details: %w", err)
	}
	return details.AvailableBalanceCross, nil
}

// instrumentResponse wraps the API response which nests data under "instrument" key.
type instrumentResponse struct {
	Instrument models.InstrumentData `json:"instrument"`
}

// GetInstrumentData fetches market instrument details for a symbol with retry logic.
func (api *CoinDCXAPI) GetInstrumentData(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error) {
	return withRetry(ctx, DefaultRetryConfig(), func() (*models.InstrumentDataWrapper, error) {
		return api.getInstrumentDataOnce(ctx, symbol)
	})
}

// getInstrumentDataOnce performs a single attempt to fetch instrument data.
func (api *CoinDCXAPI) getInstrumentDataOnce(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error) {
	pair := api.ConvertSymbolToPair(symbol)
	url := fmt.Sprintf("%s/exchange/v1/derivatives/futures/data/instrument?pair=%s&margin_currency_short_name=USDT",
		api.baseURL, pair)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("instrument data status %d", resp.StatusCode)
	}

	var wrapper instrumentResponse
	if err := json.NewDecoder(resp.Body).Decode(&wrapper); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &models.InstrumentDataWrapper{
		Instrument: wrapper.Instrument,
		Symbol:     symbol,
	}, nil
}

// GetPricePrecision returns the price precision (number of decimals) for a symbol.
func (api *CoinDCXAPI) GetPricePrecision(symbol string) int {
	if api.marketInfo == nil {
		return 2 // default
	}

	md, err := api.marketInfo.get(symbol)
	if err != nil {
		return 2 // default
	}

	pInc := md.Instrument.PriceIncrement
	if pInc <= 0 {
		return 2
	}

	return decimalsFromIncrement(pInc)
}

// CoinDCXAPIAdapter wraps CoinDCXAPI to implement interfaces.ExchangeAPI.
// This adapter converts concrete types to interface types for abstraction.
type CoinDCXAPIAdapter struct {
	*CoinDCXAPI
}

// NewCoinDCXAPIAdapter creates a new adapter that implements interfaces.ExchangeAPI.
func NewCoinDCXAPIAdapter(api *CoinDCXAPI) *CoinDCXAPIAdapter {
	return &CoinDCXAPIAdapter{CoinDCXAPI: api}
}

// GetTicker implements interfaces.MarketDataProvider.
func (a *CoinDCXAPIAdapter) GetTicker(ctx context.Context, symbol string) (interfaces.TickerResult, error) {
	return a.CoinDCXAPI.GetTicker(ctx, symbol)
}

// GetAllTickers implements interfaces.MarketDataProvider.
func (a *CoinDCXAPIAdapter) GetAllTickers(ctx context.Context) (map[string]float64, error) {
	return a.CoinDCXAPI.GetAllTickers(ctx)
}

// GetKlinesWithEndTime implements interfaces.MarketDataProvider.
func (a *CoinDCXAPIAdapter) GetKlinesWithEndTime(ctx context.Context, symbol, interval string, limit int, endTime int64) (models.CandleSlice, error) {
	return a.CoinDCXAPI.GetKlinesWithEndTime(ctx, symbol, interval, limit, endTime)
}

// PlaceOrder implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) PlaceOrder(
	ctx context.Context,
	symbol string,
	price float64,
	side string,
	orderType string,
	quantity float64,
	stopLoss float64,
	takeProfit float64,
	leverage int,
) (interfaces.OrderResult, error) {
	return a.CoinDCXAPI.PlaceOrder(ctx, symbol, price, side, orderType, quantity, stopLoss, takeProfit, leverage)
}

// GetFuturesOrders implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) GetFuturesOrders(ctx context.Context, status, side string, page, size int) ([]interfaces.FuturesOrder, error) {
	orders, err := a.CoinDCXAPI.GetFuturesOrders(ctx, status, side, page, size)
	if err != nil {
		return nil, err
	}

	// Convert to interface slice
	result := make([]interfaces.FuturesOrder, len(orders))
	for i, o := range orders {
		result[i] = o
	}
	return result, nil
}

// CreatePositionTPSL implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) CreatePositionTPSL(ctx context.Context, positionID string, pair string, takeProfit, stopLoss float64) (*interfaces.TPSLResult, error) {
	return a.CoinDCXAPI.CreatePositionTPSL(ctx, positionID, pair, takeProfit, stopLoss)
}

// ExitPosition implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) ExitPosition(ctx context.Context, positionID string) error {
	return a.CoinDCXAPI.ExitPosition(ctx, positionID)
}

// PartialClosePosition implements interfaces.TradingOperations.
func (a *CoinDCXAPIAdapter) PartialClosePosition(ctx context.Context, positionID, symbol, side string, quantity float64) error {
	return a.CoinDCXAPI.PartialClosePosition(ctx, positionID, symbol, side, quantity)
}

// GetPricePrecision implements interfaces.MarketDataProvider.
func (a *CoinDCXAPIAdapter) GetPricePrecision(symbol string) int {
	return a.CoinDCXAPI.GetPricePrecision(symbol)
}

// GetCrossMarginDetails implements interfaces.AccountOperations.
func (a *CoinDCXAPIAdapter) GetCrossMarginDetails(ctx context.Context) (map[string]interface{}, error) {
	details, err := a.CoinDCXAPI.GetCrossMarginDetails(ctx)
	if err != nil {
		return nil, err
	}
	if details == nil {
		return nil, nil
	}

	// Convert struct to map for interface compatibility
	return map[string]interface{}{
		"pnl":                                   details.PnL,
		"maintenance_margin":                    details.MaintenanceMargin,
		"available_wallet_balance":              details.AvailableWalletBalance,
		"total_wallet_balance":                  details.TotalWalletBalance,
		"total_initial_margin":                  details.TotalInitialMargin,
		"total_initial_margin_isolated":         details.TotalInitialMarginIsolated,
		"total_initial_margin_crossed":          details.TotalInitialMarginCrossed,
		"total_open_order_initial_margin_cross": details.TotalOpenOrderInitialMarginCross,
		"available_balance_cross":               details.AvailableBalanceCross,
		"available_balance_isolated":            details.AvailableBalanceIsolated,
		"margin_ratio_cross":                    details.MarginRatioCross,
		"withdrawable_balance":                  details.WithdrawableBalance,
		"total_account_equity":                  details.TotalAccountEquity,
		"updated_at":                            details.UpdatedAt,
	}, nil
}
