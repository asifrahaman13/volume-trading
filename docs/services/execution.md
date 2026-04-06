# Execution Service

**Purpose**: Execute trades instantly via Redis pub/sub when orderflow signals are detected.

---

## Overview

The Execution Service subscribes to the orderflow signals channel and executes trades immediately when signals are published. This provides ultra-low latency execution.

## Architecture

```
Orderflow Service
         │
         │ Pub/Sub
         ▼
┌─────────────────┐
│ Execution       │
│ Service         │
│                 │
│ - Subscribe     │
│ - Validate      │
│ - Execute       │
│ - Notify        │
└─────────────────┘
         │
         ├──────────────┐
         ▼              ▼
    Exchange API    Telegram
```

## Real-time Pub/Sub Execution

The service subscribes to the Redis pub/sub channel for instant signal delivery:

```go
// Subscribe to orderflow signals channel
channel := redis.BuildKey("orderflow", "signals:update")
msgChan, cleanup, _ := redis.Subscribe(ctx, channel)

for msg := range msgChan {
    // Process signal immediately - no polling delay
    handleRealtimeSignal(ctx, msg)
}
```

## Signal Processing

When a signal is received:

1. **Parse** the watchlist data from the message
2. **Validate** position limits and cooldowns
3. **Check** if already have a position in the symbol
4. **Calculate** position size based on risk parameters
5. **Execute** market order
6. **Send** Telegram notification (in background)

```go
func handleRealtimeSignal(ctx context.Context, msg string) {
    // Parse signal
    var watchlistData models.WatchlistCacheData
    json.Unmarshal([]byte(msg), &watchlistData)
    
    // Validate
    if positionLimitReached() { return }
    if cooldownActive() { return }
    if hasOpenPosition() { return }
    
    // Execute
    executeOrderflowTrade(ctx, symbol, watchlistData, ...)
    
    // Notify (background)
    go notificationService.NotifyTradeExecution(ctx, notification)
}
```

## Risk Management

### Fixed SL/TP Percentages

```go
const slPct = 0.0025  // 0.25% stop loss
const tpPct = 0.0055  // 0.55% take profit (2.2 R:R)

// LONG
stopLoss = currentPrice * (1 - slPct)
takeProfit = currentPrice * (1 + tpPct)

// SHORT
stopLoss = currentPrice * (1 + slPct)
takeProfit = currentPrice * (1 - tpPct)
```

### Position Sizing

Position size is calculated based on max risk per trade:

```go
// Risk Amount = Account Equity × Max Risk Per Trade %
// Position Size = Risk Amount / (SL Distance % × Entry Price)

riskAmount := accountEquity * maxRiskPerTradePct / 100
positionSize := riskAmount / (slDistance * entryPrice)
```

## Configuration

```yaml
# configs/scalping/service_execution.yaml

strategy:
  strategy_execution:
    enabled: true
    execution_enabled: true
    order_type: "market"
    leverage: 1
    
    # Risk Management
    max_risk_per_trade_pct: 1.0   # Max 1% account risk
    max_position_pct: 0.95        # Max 95% of equity
    min_risk_reward_ratio: 2.0
    
    # Cooldown
    trade_cooldown_enabled: true
    trade_cooldown_minutes: 5
```

## Telegram Notifications

Every executed trade sends a detailed Telegram notification:

```
🟢 LONG TRADE EXECUTED
━━━━━━━━━━━━━━━━━━━━━━━━━━━

BTCUSDT on Binance
⏰ 03 Apr 2026, 10:00:15 UTC
🆔 Order: abc123

📍 Entry Details
├ Entry: 65000.000000
├ Stop Loss: 64837.500000 (0.25%)
└ Take Profit: 65357.500000 (0.55%)

💰 Position
├ Size: 0.0015
├ Value: $97.50
└ Leverage: 1x

📈 Risk Metrics
├ R:R Ratio: 1:2.20
├ Risk: $0.24
└ Target: $0.54

📊 Orderflow Analysis
├ Algorithms: delta_exhaustion, absorption
├ Score: 2.00
├ Buy Vol: 125000
├ Sell Vol: 45000
├ Delta: 80000
├ Imbalances: 5 (ratio: 4.25)
└ Confirmation: price_action

📉 Volume Profile
└ Level: VAL
```

## Running

```bash
make execution
# or
go run ./cmd/service_execution --config ./configs/service_execution.yaml
```

## Latency

| Stage | Latency |
|-------|---------|
| Signal Detection | ~15s (candle close) |
| Pub/Sub Delivery | <10ms |
| Order Execution | <100ms |
| **Total** | **~15 seconds** |

The main latency is waiting for the 15-second candle to close. Once the signal is published, execution happens in milliseconds.
