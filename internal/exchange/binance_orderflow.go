// Package exchange provides exchange API implementations and factory functions.
package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog/log"
	"golang.org/x/time/rate"
)

// Global Binance rate limit state shared across all providers
var (
	globalBinanceRetryAfter    time.Time
	globalBinanceRetryAfterMu  sync.RWMutex
	globalBinanceRateLimiter   *rate.Limiter
	globalBinanceRateLimiterMu sync.Mutex
)

// GetGlobalBinanceRateLimiter returns the shared rate limiter, creating it if needed.
func GetGlobalBinanceRateLimiter(rateLimit float64) *rate.Limiter {
	globalBinanceRateLimiterMu.Lock()
	defer globalBinanceRateLimiterMu.Unlock()

	if globalBinanceRateLimiter == nil {
		if rateLimit <= 0 {
			rateLimit = 5 // Default to 5 requests per second
		}
		globalBinanceRateLimiter = rate.NewLimiter(rate.Limit(rateLimit), 1)
		log.Info().Float64("rate_limit", rateLimit).Msg("🔧 Created global Binance rate limiter")
	}
	return globalBinanceRateLimiter
}

// SetGlobalBinanceRetryAfter sets the global retry-after time when rate limited.
func SetGlobalBinanceRetryAfter(retryAt time.Time) {
	globalBinanceRetryAfterMu.Lock()
	defer globalBinanceRetryAfterMu.Unlock()
	if retryAt.After(globalBinanceRetryAfter) {
		globalBinanceRetryAfter = retryAt
		log.Warn().Time("retry_after", retryAt).Msg("⚠️ Global Binance rate limit set")
	}
}

// IsGlobalBinanceRateLimited checks if we're globally rate limited.
func IsGlobalBinanceRateLimited() (bool, time.Time) {
	globalBinanceRetryAfterMu.RLock()
	defer globalBinanceRetryAfterMu.RUnlock()
	if time.Now().Before(globalBinanceRetryAfter) {
		return true, globalBinanceRetryAfter
	}
	return false, time.Time{}
}

// BinanceOrderflowProvider implements OrderflowDataProvider for Binance Futures.
type BinanceOrderflowProvider struct {
	baseURL     string
	client      *http.Client
	rateLimiter *rate.Limiter // Uses global rate limiter
}

// Compile-time interface verification
var _ interfaces.OrderflowDataProvider = (*BinanceOrderflowProvider)(nil)

// NewBinanceOrderflowProvider creates a new Binance orderflow data provider.
// Uses global shared rate limiter.
func NewBinanceOrderflowProvider() *BinanceOrderflowProvider {
	return &BinanceOrderflowProvider{
		baseURL: "https://fapi.binance.com",
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
		rateLimiter: GetGlobalBinanceRateLimiter(5), // 5 requests per second default
	}
}

// NewBinanceOrderflowProviderWithConfig creates a new Binance orderflow provider with custom config.
func NewBinanceOrderflowProviderWithConfig(baseURL string, timeout time.Duration, rateLimit float64) *BinanceOrderflowProvider {
	if baseURL == "" {
		baseURL = "https://fapi.binance.com"
	}
	if rateLimit <= 0 {
		rateLimit = 5 // Default to 5 requests per second
	}

	log.Info().
		Float64("rate_limit", rateLimit).
		Str("base_url", baseURL).
		Msg("🔧 Creating Binance orderflow provider with global rate limiter")

	return &BinanceOrderflowProvider{
		baseURL: baseURL,
		client: &http.Client{
			Timeout: timeout,
		},
		rateLimiter: GetGlobalBinanceRateLimiter(rateLimit),
	}
}

// IsRateLimited returns true if the provider is currently rate limited (uses global state).
func (p *BinanceOrderflowProvider) IsRateLimited() (bool, time.Time) {
	return IsGlobalBinanceRateLimited()
}

// CheckBanStatus makes a lightweight test request to check if we're currently banned.
// Call this at startup before processing symbols.
func (p *BinanceOrderflowProvider) CheckBanStatus(ctx context.Context) error {
	// Make a simple ping request to check status
	url := fmt.Sprintf("%s/fapi/v1/ping", p.baseURL)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return fmt.Errorf("create ping request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("ping request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 418 || resp.StatusCode == 429 {
		retryAfter := resp.Header.Get("Retry-After")
		if retryAfter != "" {
			if seconds, err := strconv.Atoi(retryAfter); err == nil {
				SetGlobalBinanceRetryAfter(time.Now().Add(time.Duration(seconds) * time.Second))
				return fmt.Errorf("binance API is rate limited, retry after %d seconds", seconds)
			}
		}
		return fmt.Errorf("binance API returned %d, likely rate limited", resp.StatusCode)
	}

	log.Info().Msg("✅ Binance API is accessible (not rate limited)")
	return nil
}

// FetchFootprintCandles fetches footprint candles from Binance aggTrades API.
// Uses the paginated fetchAggTradesByTime to get all trades in the time range.
func (p *BinanceOrderflowProvider) FetchFootprintCandles(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) ([]models.FootprintCandle, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100 // Cap at 100 candles
	}

	// Check rate limit
	if limited, retryAt := p.IsRateLimited(); limited {
		return nil, fmt.Errorf("binance rate limit: backing off until %s", retryAt.Format(time.RFC3339))
	}

	// Calculate time range
	endTime = endTime.Truncate(timeframe).Add(timeframe) // Include current forming candle
	startTime := endTime.Add(-time.Duration(limit) * timeframe)

	// Fetch all trades in the time range (fetchAggTradesByTime handles pagination)
	allTrades, err := p.fetchAggTradesByTime(ctx, symbol, startTime.UnixMilli(), endTime.UnixMilli())
	if err != nil {
		return nil, err
	}

	if len(allTrades) == 0 {
		return []models.FootprintCandle{}, nil
	}

	// Aggregate trades into footprint candles
	return p.aggregateToFootprintCandles(allTrades, timeframe, limit), nil
}

// fetchAggTradesByTime fetches trades using startTime/endTime with pagination.
// If we get 1000 trades (the limit), we paginate using fromId to get all trades.
func (p *BinanceOrderflowProvider) fetchAggTradesByTime(ctx context.Context, symbol string, startTimeMs, endTimeMs int64) ([]interfaces.AggTrade, error) {
	var allTrades []interfaces.AggTrade

	// First request with time range
	url := fmt.Sprintf("%s/fapi/v1/aggTrades?symbol=%s&startTime=%d&endTime=%d&limit=1000",
		p.baseURL, symbol, startTimeMs, endTimeMs)
	trades, err := p.doFetchAggTrades(ctx, url, symbol)
	if err != nil {
		return nil, err
	}
	allTrades = append(allTrades, trades...)

	// Paginate if we got exactly 1000 trades (might be more)
	for len(trades) == 1000 {
		lastTrade := trades[len(trades)-1]
		// Check if last trade is still within our time range
		if lastTrade.Timestamp >= endTimeMs {
			break
		}

		// Fetch more using fromId (last trade ID + 1)
		trades, err = p.fetchAggTradesByID(ctx, symbol, lastTrade.AggTradeID+1)
		if err != nil {
			log.Warn().Err(err).Str("symbol", symbol).Msg("Pagination fetch failed")
			break
		}

		// Filter trades within our time range
		for _, t := range trades {
			if t.Timestamp <= endTimeMs {
				allTrades = append(allTrades, t)
			}
		}

		// If we got less than 1000 or last trade is past our end time, we're done
		if len(trades) < 1000 || (len(trades) > 0 && trades[len(trades)-1].Timestamp >= endTimeMs) {
			break
		}
	}

	return allTrades, nil
}

// fetchAggTradesByID fetches trades using fromId for pagination.
func (p *BinanceOrderflowProvider) fetchAggTradesByID(ctx context.Context, symbol string, fromID int64) ([]interfaces.AggTrade, error) {
	url := fmt.Sprintf("%s/fapi/v1/aggTrades?symbol=%s&fromId=%d&limit=1000",
		p.baseURL, symbol, fromID)
	return p.doFetchAggTrades(ctx, url, symbol)
}

// doFetchAggTrades performs the actual HTTP request to fetch trades.
func (p *BinanceOrderflowProvider) doFetchAggTrades(ctx context.Context, url string, symbol string) ([]interfaces.AggTrade, error) {
	// Check global rate limit first
	if limited, retryAt := IsGlobalBinanceRateLimited(); limited {
		return nil, fmt.Errorf("binance rate limit: backing off until %s", retryAt.Format(time.RFC3339))
	}

	// Wait for rate limiter before making request
	if p.rateLimiter != nil {
		if err := p.rateLimiter.Wait(ctx); err != nil {
			return nil, fmt.Errorf("rate limiter wait: %w", err)
		}
	}

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch aggTrades: %w", err)
	}
	defer resp.Body.Close()

	// Handle rate limiting - set global state
	if resp.StatusCode == 418 || resp.StatusCode == 429 {
		retrySeconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		if retrySeconds <= 0 {
			retrySeconds = 60
		}
		retryAt := time.Now().Add(time.Duration(retrySeconds) * time.Second)
		SetGlobalBinanceRetryAfter(retryAt)
		log.Warn().
			Int("status", resp.StatusCode).
			Int("retry_after_seconds", retrySeconds).
			Str("symbol", symbol).
			Time("retry_at", retryAt).
			Msg("⚠️ Binance rate limit hit, global backoff set")
		return nil, fmt.Errorf("binance rate limit: %d (retry after %ds)", resp.StatusCode, retrySeconds)
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("binance API error: %d", resp.StatusCode)
	}

	// Parse response
	var rawTrades []struct {
		AggTradeID   int64  `json:"a"`
		Price        string `json:"p"`
		Quantity     string `json:"q"`
		FirstTradeID int64  `json:"f"`
		LastTradeID  int64  `json:"l"`
		Timestamp    int64  `json:"T"`
		IsBuyerMaker bool   `json:"m"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&rawTrades); err != nil {
		return nil, fmt.Errorf("decode aggTrades: %w", err)
	}

	// Convert to interface type
	trades := make([]interfaces.AggTrade, len(rawTrades))
	for i, t := range rawTrades {
		price, _ := strconv.ParseFloat(t.Price, 64)
		qty, _ := strconv.ParseFloat(t.Quantity, 64)
		trades[i] = interfaces.AggTrade{
			AggTradeID:   t.AggTradeID,
			Price:        price,
			Quantity:     qty,
			FirstTradeID: t.FirstTradeID,
			LastTradeID:  t.LastTradeID,
			Timestamp:    t.Timestamp,
			IsBuyerMaker: t.IsBuyerMaker,
		}
	}

	return trades, nil
}

// FetchAggTradesRange fetches aggTrades for a time range with parallel chunking.
// This is useful for CVD calculation where we need all trades in a range.
func (p *BinanceOrderflowProvider) FetchAggTradesRange(ctx context.Context, symbol string, startTime, endTime time.Time, maxConcurrent int) ([]interfaces.AggTrade, error) {
	if maxConcurrent <= 0 {
		maxConcurrent = 5
	}

	// Chunk into 2-hour segments (Binance returns max 1000 trades per request)
	chunkDuration := 2 * time.Hour

	type chunkResult struct {
		startTime int64
		endTime   int64
		trades    []interfaces.AggTrade
		err       error
	}

	var chunks []struct{ start, end time.Time }
	currentEnd := endTime
	for currentEnd.After(startTime) {
		currentStart := currentEnd.Add(-chunkDuration)
		if currentStart.Before(startTime) {
			currentStart = startTime
		}
		chunks = append(chunks, struct{ start, end time.Time }{currentStart, currentEnd})
		currentEnd = currentStart
	}

	log.Debug().
		Str("symbol", symbol).
		Int("chunks", len(chunks)).
		Time("start", startTime).
		Time("end", endTime).
		Msg("📊 FetchAggTradesRange: chunking time range")

	// Fetch chunks in parallel with semaphore
	results := make(chan chunkResult, len(chunks))
	semaphore := make(chan struct{}, maxConcurrent)

	var wg sync.WaitGroup
	for _, chunk := range chunks {
		wg.Add(1)
		go func(start, end time.Time) {
			defer wg.Done()
			semaphore <- struct{}{}        // Acquire
			defer func() { <-semaphore }() // Release

			trades, err := p.fetchAggTradesByTime(ctx, symbol, start.UnixMilli(), end.UnixMilli())
			results <- chunkResult{startTime: start.UnixMilli(), endTime: end.UnixMilli(), trades: trades, err: err}
		}(chunk.start, chunk.end)
	}

	// Close results channel when all goroutines complete
	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect results
	chunkMap := make(map[int64][]interfaces.AggTrade)
	for result := range results {
		if result.err != nil {
			log.Warn().
				Err(result.err).
				Str("symbol", symbol).
				Time("chunk_start", time.UnixMilli(result.startTime)).
				Time("chunk_end", time.UnixMilli(result.endTime)).
				Msg("Chunk fetch failed")
			continue
		}
		log.Debug().
			Str("symbol", symbol).
			Time("chunk_start", time.UnixMilli(result.startTime)).
			Time("chunk_end", time.UnixMilli(result.endTime)).
			Int("trades", len(result.trades)).
			Msg("📊 Chunk fetched")
		chunkMap[result.startTime] = result.trades
	}

	// Sort chunks by start time and combine
	var sortedKeys []int64
	for k := range chunkMap {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Slice(sortedKeys, func(i, j int) bool { return sortedKeys[i] < sortedKeys[j] })

	var allTrades []interfaces.AggTrade
	for _, k := range sortedKeys {
		allTrades = append(allTrades, chunkMap[k]...)
	}

	return allTrades, nil
}

// aggregateToFootprintCandles converts raw trades to footprint candles.
func (p *BinanceOrderflowProvider) aggregateToFootprintCandles(trades []interfaces.AggTrade, timeframe time.Duration, limit int) []models.FootprintCandle {
	timeframeSecs := int64(timeframe.Seconds())

	type candleData struct {
		Open, High, Low, Close float64
		BuyVol, SellVol        float64
		FirstTime              int64
		Levels                 map[string]*models.PriceLevel
	}

	candleMap := make(map[int64]*candleData)

	for _, trade := range trades {
		candleTime := (trade.Timestamp / 1000 / timeframeSecs) * timeframeSecs
		isBuy := !trade.IsBuyerMaker

		candle, exists := candleMap[candleTime]
		if !exists {
			candle = &candleData{
				Open:      trade.Price,
				High:      trade.Price,
				Low:       trade.Price,
				Close:     trade.Price,
				FirstTime: trade.Timestamp,
				Levels:    make(map[string]*models.PriceLevel),
			}
			candleMap[candleTime] = candle
		}

		// Update OHLC
		if trade.Price > candle.High {
			candle.High = trade.Price
		}
		if trade.Price < candle.Low {
			candle.Low = trade.Price
		}
		candle.Close = trade.Price

		// Update volumes
		if isBuy {
			candle.BuyVol += trade.Quantity
		} else {
			candle.SellVol += trade.Quantity
		}

		// Update price level
		priceKey := fmt.Sprintf("%.8f", trade.Price)
		level, exists := candle.Levels[priceKey]
		if !exists {
			level = &models.PriceLevel{Price: trade.Price}
			candle.Levels[priceKey] = level
		}
		if isBuy {
			level.BuyVol += trade.Quantity
			level.BuyCount++
		} else {
			level.SellVol += trade.Quantity
			level.SellCount++
		}
		level.Delta = level.BuyVol - level.SellVol
	}

	// Convert to slice
	var candles []models.FootprintCandle
	for ts, data := range candleMap {
		levels := make([]models.PriceLevel, 0, len(data.Levels))
		for _, level := range data.Levels {
			levels = append(levels, *level)
		}

		// Sort levels by price descending
		sort.Slice(levels, func(i, j int) bool {
			return levels[i].Price > levels[j].Price
		})

		candles = append(candles, models.FootprintCandle{
			Timestamp:  time.Unix(ts, 0),
			Open:       data.Open,
			High:       data.High,
			Low:        data.Low,
			Close:      data.Close,
			BuyVolume:  data.BuyVol,
			SellVolume: data.SellVol,
			Delta:      data.BuyVol - data.SellVol,
			Levels:     levels,
		})
	}

	// Sort by timestamp
	sort.Slice(candles, func(i, j int) bool {
		return candles[i].Timestamp.Before(candles[j].Timestamp)
	})

	// Limit to requested count (most recent)
	if len(candles) > limit {
		candles = candles[len(candles)-limit:]
	}

	return candles
}
