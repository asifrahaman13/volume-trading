package market

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/dto"
	"github.com/asifr/quant-trading/server/handlers"
	"github.com/rs/zerolog/log"
)

// Controller handles market data API endpoints.
type Controller struct {
	api             interfaces.ExchangeAPI
	redis           *repository.RedisRepository
	symbols         []string
	exchangeName    string
	profileConfig   *ProfileConfig
	binanceProvider *exchange.BinanceOrderflowProvider // Binance API provider for aggTrades
}

// ProfileConfig holds timeframe settings from the trading profile.
type ProfileConfig struct {
	Profile               string
	DirectionTimeframe    string
	DirectionMaxCandles   int
	LiquidationTimeframe  string
	LiquidationMaxCandles int
	CHOCHTimeframe        string
	CHOCHMaxAgeCandles    int
	ExecutionTimeframe    string
	LTFTimeframe          string
	LTFCandles            int
}

// NewController creates a new market controller.
func NewController(api interfaces.ExchangeAPI, redis *repository.RedisRepository, symbols []string, exchangeName string) *Controller {
	return &Controller{
		api:             api,
		redis:           redis,
		symbols:         symbols,
		exchangeName:    exchangeName,
		binanceProvider: exchange.NewBinanceOrderflowProviderWithConfig("", 10*time.Second, 7), // 7 req/s default
	}
}

// NewControllerWithRateLimit creates a new market controller with custom Binance rate limit.
func NewControllerWithRateLimit(api interfaces.ExchangeAPI, redis *repository.RedisRepository, symbols []string, exchangeName string, binanceRateLimit float64) *Controller {
	if binanceRateLimit <= 0 {
		binanceRateLimit = 7
	}
	return &Controller{
		api:             api,
		redis:           redis,
		symbols:         symbols,
		exchangeName:    exchangeName,
		binanceProvider: exchange.NewBinanceOrderflowProviderWithConfig("", 10*time.Second, binanceRateLimit),
	}
}

// SetProfileConfig sets the profile configuration for timeframes.
func (c *Controller) SetProfileConfig(cfg *ProfileConfig) {
	c.profileConfig = cfg
}

// Candles fetches candlestick data for charts.
// @Summary Get candlestick data
// @Description Fetches OHLC candlestick data for a trading symbol
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param timeframe query string false "Candle timeframe" default(15m) Enums(1m, 5m, 15m, 30m, 1h, 4h, 1d)
// @Param limit query int false "Number of candles" default(300) minimum(1) maximum(3000)
// @Param end_time query int false "End timestamp (unix seconds) for historical data"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} dto.ChartCandle
// @Router /chart/candles [get]
func (c *Controller) Candles(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	timeframe := r.URL.Query().Get("timeframe")
	limitStr := r.URL.Query().Get("limit")
	endTimeStr := r.URL.Query().Get("end_time")

	limit := 300
	if limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 3000 {
			limit = parsed
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var candles models.CandleSlice
	var err error

	// If end_time is provided, fetch historical data ending at that time
	if endTimeStr != "" {
		endTime, parseErr := strconv.ParseInt(endTimeStr, 10, 64)
		if parseErr == nil && endTime > 0 {
			candles, err = c.api.GetKlinesWithEndTime(ctx, symbol, timeframe, limit, endTime)
		} else {
			candles, err = c.api.GetKlines(ctx, symbol, timeframe, limit, false)
		}
	} else {
		candles, err = c.api.GetKlines(ctx, symbol, timeframe, limit, false)
	}

	if err != nil {
		log.Error().Err(err).Str("symbol", symbol).Str("timeframe", timeframe).Msg("Failed to fetch candles")
		handlers.Empty(w)
		return
	}

	result := make([]dto.ChartCandle, 0, len(candles))
	for _, candle := range candles {
		result = append(result, dto.ChartCandle{
			Time:   candle.Timestamp.Unix(),
			Open:   candle.Open,
			High:   candle.High,
			Low:    candle.Low,
			Close:  candle.Close,
			Volume: candle.Volume,
		})
	}

	handlers.OK(w, result)
}

// Liquidation fetches liquidation zones for chart overlay.
// @Summary Get liquidation zones for a symbol
// @Description Fetches support/resistance zones and liquidity targets for chart overlay
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} dto.LiquidationZone
// @Router /chart/liquidation [get]
func (c *Controller) Liquidation(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")

	data := c.fetchLiquidationData(symbol)
	if data == nil {
		handlers.Empty(w)
		return
	}

	handlers.OK(w, convertToChartZones(data))
}

// AllLiquidation fetches liquidation data for all symbols with watchlist status.
// @Summary Get all liquidation data
// @Description Fetches liquidation zones for all symbols with watchlist status
// @Tags Liquidation
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} models.LiquidationWithWatchlist
// @Router /liquidation/all [get]
func (c *Controller) AllLiquidation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Use Volume Profile data instead of old liquidation data
	vpPattern := c.redis.BuildKey(c.exchangeName, "volumeprofile", "*")
	vpKeys, err := c.redis.Keys(ctx, vpPattern)
	if err != nil {
		log.Error().Err(err).Msg("Failed to get volume profile keys")
		handlers.Empty(w)
		return
	}

	watchlistPattern := c.redis.BuildKey(c.exchangeName, "watchlist", "*")
	watchlistKeys, _ := c.redis.Keys(ctx, watchlistPattern)
	watchlistSymbols := make(map[string]bool)
	for _, key := range watchlistKeys {
		parts := strings.Split(key, ":")
		if len(parts) >= 1 {
			watchlistSymbols[parts[len(parts)-1]] = true
		}
	}

	// Fetch all volume profile data in parallel
	type fetchResult struct {
		key  string
		data string
		err  error
	}

	resultsChan := make(chan fetchResult, len(vpKeys))
	var wg sync.WaitGroup

	for _, key := range vpKeys {
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			data, err := c.redis.Get(ctx, k)
			resultsChan <- fetchResult{key: k, data: data, err: err}
		}(key)
	}

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect volume profile data and convert to liquidation format
	vpData := make(map[string]models.VolumeProfileCacheData)
	for result := range resultsChan {
		if result.err != nil || result.data == "" {
			continue
		}
		var item models.VolumeProfileCacheData
		if err := json.Unmarshal([]byte(result.data), &item); err != nil {
			continue
		}
		vpData[item.Symbol] = item
	}

	// Fetch watchlist data in parallel for symbols that have watchlist
	watchlistData := make(map[string]models.WatchlistCacheData)
	if len(watchlistSymbols) > 0 {
		wlResultsChan := make(chan struct {
			symbol string
			data   models.WatchlistCacheData
		}, len(watchlistSymbols))
		var wlWg sync.WaitGroup

		for symbol := range watchlistSymbols {
			wlWg.Add(1)
			go func(sym string) {
				defer wlWg.Done()
				wKey := c.redis.BuildKey(c.exchangeName, "watchlist", sym)
				if wData, err := c.redis.Get(ctx, wKey); err == nil && wData != "" {
					var wd models.WatchlistCacheData
					if json.Unmarshal([]byte(wData), &wd) == nil {
						wlResultsChan <- struct {
							symbol string
							data   models.WatchlistCacheData
						}{symbol: sym, data: wd}
					}
				}
			}(symbol)
		}

		go func() {
			wlWg.Wait()
			close(wlResultsChan)
		}()

		for result := range wlResultsChan {
			watchlistData[result.symbol] = result.data
		}
	}

	// Build results - convert VP data to liquidation-like format for frontend compatibility
	results := make([]models.VolumeProfileWithWatchlist, 0, len(vpData))
	for _, vp := range vpData {
		entry := ""
		if wd, ok := watchlistData[vp.Symbol]; ok {
			if wd.CandleSignal != nil {
				entry = models.EntryZoneTypeCandleVolume
			}
		}

		results = append(results, models.VolumeProfileWithWatchlist{
			VolumeProfileCacheData: vp,
			HasWatchlist:           watchlistSymbols[vp.Symbol],
			WatchlistEntry:         entry,
		})
	}

	handlers.OK(w, results)
}

// Watchlist fetches watchlist data for chart overlay.
// @Summary Get watchlist data for a symbol
// @Description Fetches watchlist execution signals for a symbol
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} models.WatchlistCacheData
// @Router /chart/watchlist [get]
func (c *Controller) Watchlist(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		handlers.OK(w, models.WatchlistCacheData{})
		return
	}

	data := c.fetchWatchlistData(symbol)
	if data == nil {
		handlers.OK(w, models.WatchlistCacheData{})
		return
	}

	handlers.OK(w, data)
}

// Execution returns empty data (legacy endpoint).
// @Summary Get execution data (deprecated)
// @Description Legacy endpoint - returns empty data
// @Tags Liquidation
// @Accept json
// Ticker fetches real-time futures prices with short-term caching.
// @Summary Get real-time ticker prices
// @Description Fetches current prices for all trading symbols with 5-second caching
// @Tags Market
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} map[string]float64
// @Router /ticker [get]
func (c *Controller) Ticker(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Try cache first (5 second TTL for ticker data)
	cacheKey := c.redis.BuildKey("cache", c.exchangeName, "ticker")
	if cached, err := c.redis.Get(ctx, cacheKey); err == nil && cached != "" {
		var prices map[string]float64
		if json.Unmarshal([]byte(cached), &prices) == nil {
			handlers.OK(w, prices)
			return
		}
	}

	prices, err := c.api.GetAllTickers(ctx)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker")
		handlers.OK(w, map[string]float64{})
		return
	}

	// Cache for 5 seconds
	if cacheBytes, err := json.Marshal(prices); err == nil {
		_ = c.redis.Set(ctx, cacheKey, string(cacheBytes), 5*time.Second)
	}

	handlers.OK(w, prices)
}

// Symbols returns configured trading symbols.
// @Summary Get configured symbols
// @Description Returns list of configured trading symbols for the exchange
// @Tags Config
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} string
// @Router /config/symbols [get]
func (c *Controller) Symbols(w http.ResponseWriter, r *http.Request) {
	handlers.OK(w, c.symbols)
}

// MarketPrecision returns the price precision for a symbol.
// @Summary Get price precision
// @Description Returns the price precision (decimal places) for a trading symbol
// @Tags Market
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} dto.PrecisionResponse
// @Router /market/precision [get]
func (c *Controller) MarketPrecision(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		handlers.Error(w, http.StatusBadRequest, "symbol is required")
		return
	}

	precision := c.api.GetPricePrecision(symbol)

	handlers.OK(w, dto.PrecisionResponse{
		Symbol:    symbol,
		Precision: precision,
	})
}

// SwingPoints is deprecated - direction service has been removed.
// ChartConfig returns configuration values for the chart UI.
// @Summary Get chart configuration
// @Description Returns timeframe and candle configuration for the chart UI
// @Tags Config
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} map[string]interface{}
// @Router /config/chart [get]
func (c *Controller) ChartConfig(w http.ResponseWriter, r *http.Request) {
	config := map[string]interface{}{
		"chart": map[string]interface{}{
			"default_timeframe": "15m",
			"default_candles":   1000,
			"candle_options":    []int{100, 200, 500, 1000, 2000, 5000},
			"timeframe_options": []string{"1m", "5m", "15m", "30m", "1h", "4h", "1d"},
		},
	}

	handlers.OK(w, config)
}

func (c *Controller) fetchLiquidationData(symbol string) *models.LiquidationCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, "liquidation", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.LiquidationCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

func (c *Controller) fetchWatchlistData(symbol string) *models.WatchlistCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, "watchlist", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.WatchlistCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

func convertToChartZones(data *models.LiquidationCacheData) []dto.LiquidationZone {
	zones := make([]dto.LiquidationZone, 0)

	if data.POIZones != nil {
		if zonesSlice, ok := data.POIZones.([]interface{}); ok {
			for _, z := range zonesSlice {
				if zoneMap, ok := z.(map[string]interface{}); ok {
					low := handlers.GetFloat(zoneMap, "low")
					high := handlers.GetFloat(zoneMap, "high")
					zoneType := handlers.GetString(zoneMap, "type")
					origin := models.NormalizeZoneOrigin(handlers.GetString(zoneMap, "origin"))

					side := models.OrderSideSell
					if strings.Contains(strings.ToLower(zoneType), models.ZoneTypeSupport) {
						side = models.OrderSideBuy
					}

					zones = append(zones, dto.LiquidationZone{
						Price:  (low + high) / 2,
						Low:    low,
						High:   high,
						Side:   side,
						Type:   zoneType,
						Origin: origin,
					})
				}
			}
		}
	}

	if data.LiquidityTargets != nil {
		for _, t := range data.LiquidityTargets.SellSideLiquidity {
			zones = append(zones, dto.LiquidationZone{
				Price: t.Price,
				Side:  models.OrderSideSell,
				Type:  models.LiquidityTypeLiquidityTarget,
			})
		}
		for _, t := range data.LiquidityTargets.BuySideLiquidity {
			zones = append(zones, dto.LiquidationZone{
				Price: t.Price,
				Side:  models.OrderSideBuy,
				Type:  models.LiquidityTypeLiquidityTarget,
			})
		}
	}

	return zones
}

// BinanceFootprint returns real orderflow footprint data from Binance aggTrade stream.
// @Summary Get Binance footprint data
// @Description Fetches real orderflow footprint data with actual executed trades (buy vs sell)
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param timeframe query string false "Candle timeframe" default(5m)
// @Param limit query int false "Number of candles" default(50)
// @Param endTime query int false "End timestamp for pagination (unix ms)"
// @Success 200 {array} object "Footprint candles with price levels"
// @Router /chart/binance-footprint [get]
func (c *Controller) BinanceFootprint(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	timeframeStr := r.URL.Query().Get("timeframe")
	limitStr := r.URL.Query().Get("limit")
	endTimeStr := r.URL.Query().Get("endTime")

	if symbol == "" {
		symbol = "BTCUSDT"
	}

	// Parse timeframe (default 5m for orderflow)
	timeframe := 5 * time.Minute
	timeframeLabel := "5m"
	switch timeframeStr {
	case "1m":
		timeframe = time.Minute
		timeframeLabel = "1m"
	case "3m":
		timeframe = 3 * time.Minute
		timeframeLabel = "3m"
	case "5m":
		timeframe = 5 * time.Minute
		timeframeLabel = "5m"
	case "15m":
		timeframe = 15 * time.Minute
		timeframeLabel = "15m"
	case "30m":
		timeframe = 30 * time.Minute
		timeframeLabel = "30m"
	case "1h":
		timeframe = time.Hour
		timeframeLabel = "1h"
	case "4h":
		timeframe = 4 * time.Hour
		timeframeLabel = "4h"
	}

	limit := 100
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 500 {
			limit = l
		}
	}

	// Parse endTime for pagination (load older data)
	var endTime time.Time
	if endTimeStr != "" {
		if et, err := strconv.ParseInt(endTimeStr, 10, 64); err == nil {
			endTime = time.UnixMilli(et)
		}
	}
	if endTime.IsZero() {
		endTime = time.Now()
	}

	// Fetch from Binance REST API
	candles := c.fetchBinanceHistoricalFootprint(symbol, limit, timeframe, timeframeLabel, endTime)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Data-Source", "binance-aggtrade-rest")
	w.Header().Set("X-Candle-Count", fmt.Sprintf("%d", len(candles)))
	w.Header().Set("X-Timeframe", timeframeLabel)
	json.NewEncoder(w).Encode(candles)
}

// fetchBinanceHistoricalFootprint fetches historical aggTrades and builds footprint candles
func (c *Controller) fetchBinanceHistoricalFootprint(symbol string, candleCount int, timeframe time.Duration, timeframeLabel string, endTime time.Time) []map[string]interface{} {
	if candleCount <= 0 {
		candleCount = 100
	}
	if candleCount > 500 {
		candleCount = 500
	}

	// Calculate time range based on timeframe
	// Add one timeframe to include the current (potentially incomplete) candle
	endTime = endTime.Truncate(timeframe).Add(timeframe)
	startTime := endTime.Add(-time.Duration(candleCount) * timeframe)

	// Use the Binance provider to fetch aggTrades
	// Use maxConcurrent=1 (sequential) to avoid rate limit issues from frontend
	ctx := context.Background()
	allTrades, err := c.binanceProvider.FetchAggTradesRange(ctx, symbol, startTime, endTime, 1)
	if err != nil {
		log.Warn().Err(err).Str("symbol", symbol).Msg("Failed to fetch aggTrades from Binance")
		return []map[string]interface{}{}
	}

	if len(allTrades) == 0 {
		log.Warn().Str("symbol", symbol).Msg("No aggTrades data received from Binance")
		return []map[string]interface{}{}
	}

	// Log trade range for debugging
	if len(allTrades) > 0 {
		firstTradeTime := time.UnixMilli(allTrades[0].Timestamp)
		lastTradeTime := time.UnixMilli(allTrades[len(allTrades)-1].Timestamp)
		log.Info().
			Str("symbol", symbol).
			Int("total_trades", len(allTrades)).
			Time("first_trade", firstTradeTime).
			Time("last_trade", lastTradeTime).
			Time("requested_start", startTime).
			Time("requested_end", endTime).
			Msg("📊 aggTrades fetched from Binance")
	}

	// Aggregate trades into candles based on timeframe
	timeframeSecs := int64(timeframe.Seconds())
	candleMap := make(map[int64]*struct {
		Open, High, Low, Close float64
		BuyVol, SellVol        float64
		TradeCount             int
		FirstTradeTime         int64
		Levels                 map[string]*struct {
			Price               float64
			BuyVol, SellVol     float64
			BuyCount, SellCount int
		}
	})

	for _, trade := range allTrades {
		price := trade.Price
		qty := trade.Quantity
		// Round to timeframe boundary (unix seconds)
		candleTime := (trade.Timestamp / 1000 / timeframeSecs) * timeframeSecs
		isBuy := !trade.IsBuyerMaker

		candle, exists := candleMap[candleTime]
		if !exists {
			candle = &struct {
				Open, High, Low, Close float64
				BuyVol, SellVol        float64
				TradeCount             int
				FirstTradeTime         int64
				Levels                 map[string]*struct {
					Price               float64
					BuyVol, SellVol     float64
					BuyCount, SellCount int
				}
			}{
				Open:           price,
				High:           price,
				Low:            price,
				Close:          price,
				FirstTradeTime: trade.Timestamp,
				Levels: make(map[string]*struct {
					Price               float64
					BuyVol, SellVol     float64
					BuyCount, SellCount int
				}),
			}
			candleMap[candleTime] = candle
		}

		// Update OHLC
		if price > candle.High {
			candle.High = price
		}
		if price < candle.Low {
			candle.Low = price
		}
		candle.Close = price
		candle.TradeCount++

		// Update volumes
		if isBuy {
			candle.BuyVol += qty
		} else {
			candle.SellVol += qty
		}

		// Update price level
		priceKey := fmt.Sprintf("%.8f", price)
		level, exists := candle.Levels[priceKey]
		if !exists {
			level = &struct {
				Price               float64
				BuyVol, SellVol     float64
				BuyCount, SellCount int
			}{Price: price}
			candle.Levels[priceKey] = level
		}
		if isBuy {
			level.BuyVol += qty
			level.BuyCount++
		} else {
			level.SellVol += qty
			level.SellCount++
		}
	}

	// Convert to output format
	var result []map[string]interface{}
	for ts, candle := range candleMap {
		levels := make([]map[string]interface{}, 0, len(candle.Levels))
		var maxLevelVol float64
		for _, level := range candle.Levels {
			totalVol := level.BuyVol + level.SellVol
			if totalVol > maxLevelVol {
				maxLevelVol = totalVol
			}
			levels = append(levels, map[string]interface{}{
				"price":     level.Price,
				"buyVol":    level.BuyVol,
				"sellVol":   level.SellVol,
				"buyCount":  level.BuyCount,
				"sellCount": level.SellCount,
				"delta":     level.BuyVol - level.SellVol,
			})
		}

		// Sort levels by price descending
		sort.Slice(levels, func(i, j int) bool {
			return levels[i]["price"].(float64) > levels[j]["price"].(float64)
		})

		result = append(result, map[string]interface{}{
			"symbol":      symbol,
			"timestamp":   ts,
			"timeframe":   timeframeLabel,
			"open":        candle.Open,
			"high":        candle.High,
			"low":         candle.Low,
			"close":       candle.Close,
			"volume":      candle.BuyVol + candle.SellVol,
			"buyVolume":   candle.BuyVol,
			"sellVolume":  candle.SellVol,
			"delta":       candle.BuyVol - candle.SellVol,
			"tradeCount":  candle.TradeCount,
			"levels":      levels,
			"maxLevelVol": maxLevelVol,
		})
	}

	// Sort by timestamp
	sort.Slice(result, func(i, j int) bool {
		return result[i]["timestamp"].(int64) < result[j]["timestamp"].(int64)
	})

	// Limit to requested count
	if len(result) > candleCount {
		result = result[len(result)-candleCount:]
	}

	return result
}

// CVDData returns Cumulative Volume Delta data for a symbol.
// @Summary Get CVD data
// @Description Fetches Cumulative Volume Delta from real aggTrades data, starting from the session start time
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param timeframe query string false "Candle timeframe" default(15m)
// @Param limit query int false "Number of candles" default(300)
// @Success 200 {array} object "CVD data points"
// @Router /chart/cvd [get]
func (c *Controller) CVDData(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	timeframeStr := r.URL.Query().Get("timeframe")
	limitStr := r.URL.Query().Get("limit")

	if symbol == "" {
		symbol = "BTCUSDT"
	}

	// Parse timeframe
	timeframe := 15 * time.Minute
	switch timeframeStr {
	case "1m":
		timeframe = time.Minute
	case "3m":
		timeframe = 3 * time.Minute
	case "5m":
		timeframe = 5 * time.Minute
	case "15m":
		timeframe = 15 * time.Minute
	case "30m":
		timeframe = 30 * time.Minute
	case "1h":
		timeframe = time.Hour
	case "4h":
		timeframe = 4 * time.Hour
	case "1d":
		timeframe = 24 * time.Hour
	}

	limit := 300
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 1000 {
			limit = l
		}
	}

	// Try to get the session start time from structure VP data
	// For session-based VP (intraday), CVD should start from session start, not impulsive move end
	var startFromTime time.Time
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, "structurevp", symbol)
	log.Debug().Str("key", key).Str("symbol", symbol).Msg("Looking up structure VP for CVD")
	if data, err := c.redis.Get(ctx, key); err == nil && data != "" {
		var vpCollection models.StructureVPCollection
		if err := json.Unmarshal([]byte(data), &vpCollection); err == nil && len(vpCollection.Structures) > 0 {
			// Find the most recent structure's START time (session start for session-based VP)
			var latestStartTime time.Time
			var latestStructureType string
			for _, s := range vpCollection.Structures {
				if startTime, err := time.Parse(time.RFC3339, s.StartTime); err == nil {
					log.Debug().
						Str("symbol", symbol).
						Str("direction", s.Direction).
						Str("structure_type", s.StructureType).
						Str("start_time_str", s.StartTime).
						Time("start_time_parsed", startTime).
						Msg("Structure found")
					if startTime.After(latestStartTime) {
						latestStartTime = startTime
						latestStructureType = s.StructureType
					}
				} else {
					log.Warn().Err(err).Str("start_time", s.StartTime).Msg("Failed to parse start time")
				}
			}
			if !latestStartTime.IsZero() {
				startFromTime = latestStartTime
				log.Info().
					Str("symbol", symbol).
					Str("structure_type", latestStructureType).
					Time("session_start", latestStartTime).
					Str("session_start_local", latestStartTime.Local().Format("2006-01-02 15:04:05")).
					Int("structures", len(vpCollection.Structures)).
					Msg("📊 CVD starting from session start")
			}
		}
	} else {
		log.Debug().Str("symbol", symbol).Msg("No structure VP data found, using default CVD range")
	}

	// Fetch footprint data
	var footprintData []map[string]interface{}
	if !startFromTime.IsZero() {
		// Calculate how many candles from session start to now
		candlesSinceSessionStart := int(time.Since(startFromTime) / timeframe)
		if candlesSinceSessionStart < 10 {
			candlesSinceSessionStart = 10 // Minimum 10 candles
		}
		if candlesSinceSessionStart > 500 {
			candlesSinceSessionStart = 500 // Cap at 500
		}

		log.Info().
			Str("symbol", symbol).
			Int("candles_requested", candlesSinceSessionStart).
			Time("start_from", startFromTime).
			Msg("📊 Fetching footprint data for CVD from session start")

		footprintData = c.fetchBinanceHistoricalFootprint(symbol, candlesSinceSessionStart, timeframe, timeframeStr, time.Now())

		log.Info().
			Str("symbol", symbol).
			Int("candles_received", len(footprintData)).
			Msg("📊 Footprint data received")

		// Filter to only include candles from impulsive end onwards
		filtered := make([]map[string]interface{}, 0)
		for _, candle := range footprintData {
			ts := candle["timestamp"].(int64)
			candleTime := time.Unix(ts, 0)
			if candleTime.After(startFromTime) || candleTime.Equal(startFromTime) {
				filtered = append(filtered, candle)
			}
		}

		log.Info().
			Str("symbol", symbol).
			Int("candles_after_filter", len(filtered)).
			Msg("📊 Footprint data after filtering")

		footprintData = filtered
	} else {
		// No structure VP data, use default limit
		footprintData = c.fetchBinanceHistoricalFootprint(symbol, limit, timeframe, timeframeStr, time.Now())
	}

	// Calculate cumulative delta
	var cvd float64
	result := make([]map[string]interface{}, 0, len(footprintData))

	for _, candle := range footprintData {
		delta := candle["delta"].(float64)
		cvd += delta

		result = append(result, map[string]interface{}{
			"time":  candle["timestamp"],
			"delta": delta,
			"cvd":   cvd,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-CVD-Start", startFromTime.Format(time.RFC3339))
	w.Header().Set("X-CVD-Candles", fmt.Sprintf("%d", len(result)))
	json.NewEncoder(w).Encode(result)
}

// VolumeProfile fetches Volume Profile data for a symbol.
// @Summary Get Volume Profile data
// @Description Fetches Volume Profile analysis including POC, VAH, VAL, HVNs, and LVNs
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param exchange query string false "Exchange name" default(binance)
// @Success 200 {object} models.VolumeProfileCacheData
// @Router /chart/volume-profile [get]
func (c *Controller) VolumeProfile(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "BTCUSDT"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// Try to get from Redis cache first (include exchange name in key)
	key := c.redis.BuildKey(c.exchangeName, "volumeprofile", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		handlers.Error(w, http.StatusNotFound, "Volume Profile data not found for "+symbol)
		return
	}

	var vpData models.VolumeProfileCacheData
	if err := json.Unmarshal([]byte(data), &vpData); err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to parse Volume Profile data")
		return
	}

	handlers.OK(w, vpData)
}

// VolumeProfiles fetches all Volume Profile timeframes for a symbol.
// @Summary Get all Volume Profile timeframes for a symbol
// @Description Fetches Volume Profile analysis for all available timeframes (e.g., 1h, 4h, daily)
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param exchange query string false "Exchange name" default(binance)
// @Success 200 {array} models.VolumeProfileCacheData
// @Router /chart/volume-profiles [get]
func (c *Controller) VolumeProfiles(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "BTCUSDT"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var profiles []models.VolumeProfileCacheData

	// Get all timeframe-specific keys for this symbol
	// Pattern: {prefix}:{exchange}:volumeprofile:{symbol}:*
	pattern := c.redis.BuildKey(c.exchangeName, "volumeprofile", symbol+":*")
	keys, err := c.redis.Keys(ctx, pattern)
	if err == nil {
		for _, key := range keys {
			data, err := c.redis.Get(ctx, key)
			if err != nil || data == "" {
				continue
			}

			var vpData models.VolumeProfileCacheData
			if err := json.Unmarshal([]byte(data), &vpData); err == nil {
				profiles = append(profiles, vpData)
			}
		}
	}

	// If no timeframe-specific profiles found, try legacy single-timeframe key
	if len(profiles) == 0 {
		legacyKey := c.redis.BuildKey(c.exchangeName, "volumeprofile", symbol)
		if data, err := c.redis.Get(ctx, legacyKey); err == nil && data != "" {
			var vpData models.VolumeProfileCacheData
			if err := json.Unmarshal([]byte(data), &vpData); err == nil {
				profiles = append(profiles, vpData)
			}
		}
	}

	if len(profiles) == 0 {
		handlers.Error(w, http.StatusNotFound, "No Volume Profile data found for "+symbol)
		return
	}

	handlers.OK(w, profiles)
}

// AllVolumeProfiles fetches Volume Profile data for all symbols.
// @Summary Get all Volume Profile data
// @Description Fetches Volume Profile analysis for all symbols with watchlist status
// @Tags Chart
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(binance)
// @Success 200 {array} models.VolumeProfileWithWatchlist
// @Router /volumeprofile/all [get]
func (c *Controller) AllVolumeProfiles(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Get all structure VP keys (include exchange name in pattern)
	pattern := c.redis.BuildKey(c.exchangeName, "structurevp", "*")
	keys, err := c.redis.Keys(ctx, pattern)
	if err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to fetch Structure VP keys")
		return
	}

	// Get current watchlist signals from Redis.
	watchlistPattern := c.redis.BuildKey(c.exchangeName, "watchlist", "*")
	watchlistKeys, _ := c.redis.Keys(ctx, watchlistPattern)
	watchlistSymbols := make(map[string]string) // symbol -> vpLevelType
	for _, key := range watchlistKeys {
		data, err := c.redis.Get(ctx, key)
		if err != nil || data == "" {
			continue
		}
		var watch models.WatchlistCacheData
		if json.Unmarshal([]byte(data), &watch) == nil && watch.CandleSignal != nil {
			watchlistSymbols[watch.Symbol] = watch.MarketStructure
		}
	}

	var results []models.VolumeProfileWithWatchlist

	for _, key := range keys {
		data, err := c.redis.Get(ctx, key)
		if err != nil || data == "" {
			continue
		}

		var svpData models.StructureVPCollection
		if err := json.Unmarshal([]byte(data), &svpData); err != nil {
			continue
		}

		// Skip if no structures found
		if len(svpData.Structures) == 0 {
			continue
		}

		// Get the most recent structure's VP data for display
		// Use the LAST structure (most recent) for POC/VAH/VAL
		latestStructure := svpData.Structures[len(svpData.Structures)-1]

		// Check if symbol is in the watchlist (at key VP level)
		vpLevelType, hasWatchlist := watchlistSymbols[svpData.Symbol]

		// Build VolumeProfileCacheData from structure VP
		vpData := models.VolumeProfileCacheData{
			Symbol:       svpData.Symbol,
			Timestamp:    svpData.Timestamp,
			Timeframe:    svpData.Timeframe,
			POC:          latestStructure.POC,
			VAH:          latestStructure.VAH,
			VAL:          latestStructure.VAL,
			CurrentPrice: latestStructure.CurrentPrice,
		}

		// Determine price context
		if vpData.CurrentPrice > vpData.VAH {
			vpData.PriceRelativeToVA = "above_va"
		} else if vpData.CurrentPrice < vpData.VAL {
			vpData.PriceRelativeToVA = "below_va"
		} else {
			vpData.PriceRelativeToVA = "inside_va"
		}

		results = append(results, models.VolumeProfileWithWatchlist{
			VolumeProfileCacheData: vpData,
			HasWatchlist:           hasWatchlist,
			WatchlistEntry:         vpLevelType,
			StructureVPCount:       len(svpData.Structures),
			BullishStructures:      svpData.BullishCount,
			BearishStructures:      svpData.BearishCount,
		})
	}

	// Sort by symbol
	sort.Slice(results, func(i, j int) bool {
		return results[i].Symbol < results[j].Symbol
	})

	handlers.OK(w, results)
}

// StructureVP fetches structure-based Volume Profile data for a symbol.
// @Summary Get structure-based Volume Profile
// @Description Fetches VP data anchored to consolidation → impulsive move patterns (Order Blocks)
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(binance)
// @Success 200 {object} models.StructureVPCollection
// @Router /chart/structure-vp [get]
func (c *Controller) StructureVP(w http.ResponseWriter, r *http.Request) {
	symbol := strings.ToUpper(r.URL.Query().Get("symbol"))
	if symbol == "" {
		handlers.Error(w, http.StatusBadRequest, "symbol parameter is required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Get structure VP data from Redis
	key := c.redis.BuildKey(c.exchangeName, "structurevp", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		// Return empty collection if no data
		handlers.OK(w, models.StructureVPCollection{
			Symbol:     symbol,
			Timestamp:  time.Now().Format(time.RFC3339),
			Structures: []models.StructureVPCacheData{},
		})
		return
	}

	var svpData models.StructureVPCollection
	if err := json.Unmarshal([]byte(data), &svpData); err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to parse structure VP data")
		return
	}

	handlers.OK(w, svpData)
}
