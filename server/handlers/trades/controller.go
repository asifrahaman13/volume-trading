package trades

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/dto"
	"github.com/asifr/quant-trading/server/handlers"
)

// Controller handles trade-related API endpoints.
type Controller struct {
	api          interfaces.ExchangeAPI
	redis        *repository.RedisRepository
	exchangeName string
}

// NewController creates a new trades controller.
func NewController(api interfaces.ExchangeAPI, redis *repository.RedisRepository, exchangeName string) *Controller {
	return &Controller{
		api:          api,
		redis:        redis,
		exchangeName: exchangeName,
	}
}

// ActiveTrades returns active trades from Redis.
// @Summary Get active trades
// @Description Returns currently active trades stored in Redis
// @Tags Trades
// @Accept json
// @Produce json
// @Param symbol query string false "Filter by symbol"
// @Param side query string false "Filter by side (long/short)"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} models.Trade
// @Router /trades [get]
func (c *Controller) ActiveTrades(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()

	pattern := c.redis.BuildKey(c.exchangeName, "trade", "*")
	keys, err := c.redis.Keys(ctx, pattern)
	if err != nil {
		log.Printf("Failed to get trade keys: %v", err)
		handlers.Empty(w)
		return
	}

	trades := make([]models.Trade, 0, len(keys))
	for _, key := range keys {
		data, err := c.redis.Get(ctx, key)
		if err != nil || data == "" {
			continue
		}

		var trade models.Trade
		if err := json.Unmarshal([]byte(data), &trade); err != nil {
			continue
		}
		trades = append(trades, trade)
	}

	symbolFilter := r.URL.Query().Get("symbol")
	sideFilter := r.URL.Query().Get("side")

	handlers.OK(w, filterTrades(trades, symbolFilter, sideFilter))
}

// TradeHistory fetches and calculates PnL for completed trades.
// @Summary Get trade history
// @Description Fetches completed trades with PnL calculations, cached for 60 seconds
// @Tags Trades
// @Accept json
// @Produce json
// @Param count query int false "Limit number of positions for stats calculation"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} dto.TradeHistoryResponse
// @Router /trades/history [get]
func (c *Controller) TradeHistory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// Check for count parameter
	countStr := r.URL.Query().Get("count")
	countParam := 0
	if countStr != "" {
		if parsed, err := strconv.Atoi(countStr); err == nil && parsed > 0 {
			countParam = parsed
		}
	}

	// Try to get cached data first
	cacheKey := c.redis.BuildKey("cache", "trade_history")
	cachedData, err := c.redis.Get(ctx, cacheKey)

	var trades []dto.TradeHistory
	var positions []dto.PositionSummary

	if err == nil && cachedData != "" {
		// Use cached data
		var cached dto.TradeHistoryResponse
		if json.Unmarshal([]byte(cachedData), &cached) == nil {
			trades = cached.Trades
			positions = cached.Positions
		}
	}

	// If no cache, fetch from API
	if len(trades) == 0 {
		allOrders := c.fetchAllOrders(ctx, 5)
		if len(allOrders) == 0 {
			handlers.Empty(w)
			return
		}

		trades = matchOrdersToTrades(allOrders, c.api)
		sortTradesByExitTime(trades)
		positions = aggregateTradesByPosition(trades)

		// Cache the full result for 60 seconds
		fullResponse := dto.TradeHistoryResponse{
			Trades:    trades,
			Positions: positions,
		}
		if cacheBytes, err := json.Marshal(fullResponse); err == nil {
			_ = c.redis.Set(ctx, cacheKey, string(cacheBytes), 60*time.Second)
		}
	}

	// Apply count limit for stats calculation
	limitedPositions := positions
	if countParam > 0 && countParam < len(positions) {
		limitedPositions = positions[:countParam]
	}

	stats := calculateTradeStatsForPositions(trades, limitedPositions)

	handlers.OK(w, dto.TradeHistoryResponse{
		Trades:    trades,
		Positions: positions,
		Stats:     stats,
	})
}

func filterTrades(trades []models.Trade, symbol, side string) []models.Trade {
	if symbol == "" && side == "" {
		return trades
	}

	filtered := make([]models.Trade, 0)
	for _, t := range trades {
		if symbol != "" && t.Symbol != symbol {
			continue
		}
		if side != "" && !strings.EqualFold(t.Side, side) && !strings.EqualFold(t.Direction, side) {
			continue
		}
		filtered = append(filtered, t)
	}
	return filtered
}

func (c *Controller) fetchAllOrders(ctx context.Context, maxPages int) []map[string]interface{} {
	// Fetch first page to determine if we need more
	firstOrders, err := c.api.GetFuturesOrders(ctx, "filled", "", 1, 100)
	if err != nil {
		log.Printf("Failed to fetch orders page 1: %v", err)
		return nil
	}

	var allOrders []map[string]interface{}
	for _, o := range firstOrders {
		if raw := o.GetRaw(); raw != nil {
			allOrders = append(allOrders, raw)
		}
	}

	// If first page is not full, we're done
	if len(firstOrders) < 100 || maxPages <= 1 {
		return allOrders
	}

	// Fetch remaining pages in parallel
	type pageResult struct {
		page   int
		orders []map[string]interface{}
		err    error
	}

	remainingPages := maxPages - 1
	results := make(chan pageResult, remainingPages)
	var wg sync.WaitGroup

	for page := 2; page <= maxPages; page++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			orders, err := c.api.GetFuturesOrders(ctx, "filled", "", p, 100)
			if err != nil {
				results <- pageResult{page: p, err: err}
				return
			}

			var rawOrders []map[string]interface{}
			for _, o := range orders {
				if raw := o.GetRaw(); raw != nil {
					rawOrders = append(rawOrders, raw)
				}
			}
			results <- pageResult{page: p, orders: rawOrders}
		}(page)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect results
	pageOrders := make(map[int][]map[string]interface{})
	for result := range results {
		if result.err != nil {
			log.Printf("Failed to fetch orders page %d: %v", result.page, result.err)
			continue
		}
		pageOrders[result.page] = result.orders
	}

	// Combine in page order, stopping at first incomplete page
	for page := 2; page <= maxPages; page++ {
		orders, ok := pageOrders[page]
		if !ok || len(orders) == 0 {
			break
		}
		allOrders = append(allOrders, orders...)
		if len(orders) < 100 {
			break
		}
	}

	return allOrders
}

func matchOrdersToTrades(orders []map[string]interface{}, api interfaces.ExchangeAPI) []dto.TradeHistory {
	pairOrders := groupOrdersByPair(orders)
	var trades []dto.TradeHistory

	for pair, pairOrderList := range pairOrders {
		entries, exits := separateEntryExitOrders(pairOrderList)
		pairTrades := matchPairOrdersWithPartials(pair, entries, exits, api)
		trades = append(trades, pairTrades...)
	}

	return trades
}

func groupOrdersByPair(orders []map[string]interface{}) map[string][]map[string]interface{} {
	grouped := make(map[string][]map[string]interface{})
	for _, order := range orders {
		pair := handlers.GetString(order, "pair")
		grouped[pair] = append(grouped[pair], order)
	}
	return grouped
}

func separateEntryExitOrders(orders []map[string]interface{}) (entries, exits []map[string]interface{}) {
	for _, o := range orders {
		stage := handlers.GetString(o, "stage")
		category := handlers.GetString(o, "order_category")

		if stage == "tpsl_exit" || stage == "exit" || category == "complete_tpsl" {
			exits = append(exits, o)
		} else if stage == "default" || stage == "" {
			entries = append(entries, o)
		}
	}
	return
}

func matchPairOrdersWithPartials(pair string, entries, exits []map[string]interface{}, api interfaces.ExchangeAPI) []dto.TradeHistory {
	var trades []dto.TradeHistory

	allOrders := make([]map[string]interface{}, 0, len(entries)+len(exits))
	allOrders = append(allOrders, entries...)
	allOrders = append(allOrders, exits...)

	sort.Slice(allOrders, func(i, j int) bool {
		timeI := handlers.GetInt64(allOrders[i], "created_at")
		if timeI == 0 {
			timeI = handlers.GetInt64(allOrders[i], "updated_at")
		}
		timeJ := handlers.GetInt64(allOrders[j], "created_at")
		if timeJ == 0 {
			timeJ = handlers.GetInt64(allOrders[j], "updated_at")
		}
		return timeI < timeJ
	})

	type positionState struct {
		side      string
		quantity  float64
		avgPrice  float64
		entryTime int64
		entryFee  float64
	}
	var position *positionState

	for _, order := range allOrders {
		orderSide := handlers.GetString(order, "side")
		orderQty := handlers.GetFloat(order, "total_quantity")
		orderPrice := handlers.GetFloat(order, "avg_price")
		orderFee := handlers.GetFloat(order, "fee_amount")
		stage := handlers.GetString(order, "stage")
		category := handlers.GetString(order, "order_category")
		orderTime := handlers.GetInt64(order, "created_at")
		if orderTime == 0 {
			orderTime = handlers.GetInt64(order, "updated_at")
		}

		isExplicitExit := stage == "tpsl_exit" || stage == "exit" || category == "complete_tpsl"

		if position == nil {
			position = &positionState{
				side:      orderSide,
				quantity:  orderQty,
				avgPrice:  orderPrice,
				entryTime: orderTime,
				entryFee:  orderFee,
			}
			continue
		}

		sameDirection := position.side == orderSide

		if sameDirection && !isExplicitExit {
			totalQty := position.quantity + orderQty
			position.avgPrice = (position.avgPrice*position.quantity + orderPrice*orderQty) / totalQty
			position.quantity = totalQty
			position.entryFee += orderFee
		} else {
			closeQty := orderQty
			if closeQty > position.quantity {
				closeQty = position.quantity
			}

			proportionalEntryFee := 0.0
			if position.quantity > 0 {
				proportionalEntryFee = position.entryFee * (closeQty / position.quantity)
			}

			isPartial := closeQty < position.quantity

			trade := buildTradeHistoryFromPosition(
				pair,
				position.side,
				position.avgPrice,
				position.entryTime,
				proportionalEntryFee,
				orderPrice,
				orderTime,
				orderFee,
				closeQty,
				isPartial,
				order,
				api,
			)
			trades = append(trades, trade)

			position.quantity -= closeQty
			position.entryFee -= proportionalEntryFee

			if position.quantity <= 0.0001 {
				position = nil
			}

			if !isExplicitExit && orderQty > closeQty {
				remainingQty := orderQty - closeQty
				position = &positionState{
					side:      orderSide,
					quantity:  remainingQty,
					avgPrice:  orderPrice,
					entryTime: orderTime,
					entryFee:  orderFee * (remainingQty / orderQty),
				}
			}
		}
	}

	return trades
}

func buildTradeHistoryFromPosition(
	pair string,
	entrySide string,
	entryPrice float64,
	entryTime int64,
	entryFee float64,
	exitPrice float64,
	exitTime int64,
	exitFee float64,
	qty float64,
	isPartial bool,
	exit map[string]interface{},
	api interfaces.ExchangeAPI,
) dto.TradeHistory {
	var pnl float64
	var side string
	if entrySide == "buy" {
		side = "LONG"
		pnl = (exitPrice - entryPrice) * qty
	} else {
		side = "SHORT"
		pnl = (entryPrice - exitPrice) * qty
	}

	entryValue := entryPrice * qty
	exitValue := exitPrice * qty
	totalFees := entryFee + exitFee
	netPnL := pnl - totalFees

	pnlPercent := 0.0
	if entryValue > 0 {
		pnlPercent = (pnl / entryValue) * 100
	}

	result := "WIN"
	if netPnL < 0 {
		result = "LOSS"
	}

	exitReason := determineExitReason(exit, side, entryPrice, exitPrice)
	if isPartial {
		exitReason = "Partial " + exitReason
	}

	return dto.TradeHistory{
		Pair:       pair,
		Symbol:     api.ConvertPairToSymbol(pair),
		Side:       side,
		EntryPrice: entryPrice,
		ExitPrice:  exitPrice,
		Quantity:   qty,
		EntryValue: entryValue,
		ExitValue:  exitValue,
		PnL:        pnl,
		PnLPercent: pnlPercent,
		Fees:       totalFees,
		NetPnL:     netPnL,
		Result:     result,
		ExitReason: exitReason,
		EntryTime:  entryTime,
		ExitTime:   exitTime,
		Duration:   handlers.FormatDuration(exitTime - entryTime),
		IsPartial:  isPartial,
	}
}

func determineExitReason(exit map[string]interface{}, side string, entryPrice, exitPrice float64) string {
	category := handlers.GetString(exit, "order_category")
	if category != "complete_tpsl" {
		return "Manual"
	}

	stage := handlers.GetString(exit, "stage")
	if stage != "tpsl_exit" {
		return "Manual"
	}

	isProfit := (side == "LONG" && exitPrice > entryPrice) || (side == "SHORT" && exitPrice < entryPrice)
	if isProfit {
		return "Take Profit"
	}
	return "Stop Loss"
}

func sortTradesByExitTime(trades []dto.TradeHistory) {
	sort.Slice(trades, func(i, j int) bool {
		return trades[i].ExitTime > trades[j].ExitTime
	})
}

func aggregateTradesByPosition(trades []dto.TradeHistory) []dto.PositionSummary {
	groups := make(map[string][]dto.TradeHistory)
	for _, t := range trades {
		key := fmt.Sprintf("%s_%d", t.Pair, t.EntryTime)
		groups[key] = append(groups[key], t)
	}

	var positions []dto.PositionSummary
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}

		first := group[0]

		var totalPnL, totalFees float64
		var lastExitTime int64
		var lastExitReason string

		for _, t := range group {
			totalPnL += t.PnL
			totalFees += t.Fees
			if t.ExitTime > lastExitTime {
				lastExitTime = t.ExitTime
				if !t.IsPartial {
					lastExitReason = t.ExitReason
				}
			}
		}

		if lastExitReason == "" && len(group) > 0 {
			lastExitReason = group[len(group)-1].ExitReason
		}

		netPnL := totalPnL - totalFees
		result := "WIN"
		if netPnL < 0 {
			result = "LOSS"
		}

		positions = append(positions, dto.PositionSummary{
			Pair:       first.Pair,
			Symbol:     first.Symbol,
			Side:       first.Side,
			EntryPrice: first.EntryPrice,
			EntryTime:  first.EntryTime,
			ExitTime:   lastExitTime,
			TotalPnL:   totalPnL,
			TotalFees:  totalFees,
			NetPnL:     netPnL,
			Result:     result,
			TradeCount: len(group),
			Duration:   handlers.FormatDuration(lastExitTime - first.EntryTime),
			ExitReason: lastExitReason,
		})
	}

	sort.Slice(positions, func(i, j int) bool {
		return positions[i].ExitTime > positions[j].ExitTime
	})

	return positions
}

// calculateTradeStatsForPositions calculates stats for a given set of positions.
func calculateTradeStatsForPositions(allTrades []dto.TradeHistory, positions []dto.PositionSummary) dto.TradeStats {
	stats := dto.TradeStats{
		TotalPositions: len(positions),
	}

	// Build a set of position keys (pair + entry_time) for the limited positions
	positionKeys := make(map[string]bool)
	for _, p := range positions {
		key := fmt.Sprintf("%s_%d", p.Pair, p.EntryTime)
		positionKeys[key] = true
	}

	// Count trades that belong to the limited positions
	for _, t := range allTrades {
		key := fmt.Sprintf("%s_%d", t.Pair, t.EntryTime)
		if positionKeys[key] {
			stats.TotalTrades++
			if t.IsPartial {
				stats.PartialCount++
			}
			stats.TotalPnL += t.PnL
			stats.TotalFees += t.Fees
		}
	}
	stats.NetPnL = stats.TotalPnL - stats.TotalFees

	// Count wins/losses from the limited positions
	for _, p := range positions {
		if p.Result == "WIN" {
			stats.Wins++
		} else {
			stats.Losses++
		}
	}

	if stats.TotalPositions > 0 {
		stats.WinRate = float64(stats.Wins) / float64(stats.TotalPositions) * 100
	}

	return stats
}
