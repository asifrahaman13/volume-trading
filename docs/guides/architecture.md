# Trading System Architecture

This document describes the architecture of the Go-based trading engine implementing Volume Profile analysis and real-time Orderflow pattern detection for cryptocurrency futures scalping.

---

## Design Principles

### 1. **Volume Profile + Orderflow Strategy**
- **Volume Profile Context**: Trade at key VP levels (POC, VAH, VAL, HVN, LVN)
- **Real-time Orderflow**: WebSocket-based pattern detection on 15-second candles
- **Price Action Confirmation**: Candle structure must validate signal direction
- **Ultra-Low Latency**: Redis pub/sub for instant signal delivery

### 2. **Microservice Architecture**
- **Service Separation**: Each service has a single, focused responsibility
- **Redis Pub/Sub**: Real-time signal delivery for instant execution
- **Redis Key/Value**: Data storage and service communication
- **Config-Driven Behavior**: All trading parameters controlled via YAML configuration

### 3. **Scalping-Optimized**
- **15-second Candles**: Fast pattern detection
- **20-second TTL**: Stale signals auto-expire
- **Fixed SL/TP**: 0.25% SL, 0.55% TP (2.2 R:R)
- **Telegram Notifications**: Full trade details with orderflow data

---

## Trading Pipeline Architecture

```
┌─────────────────┐    ┌─────────────────┐    ┌─────────────────┐
│ Volume Profile  │───▶│    Watchlist    │───▶│    Orderflow    │
│ POC/VAH/VAL/HVN │    │ Symbol Selection│    │ WebSocket Trades│
└─────────────────┘    └─────────────────┘    └─────────────────┘
         │                       │                       │
   VP Analysis              At Key Levels          Pattern Detection
   + Zone Creation          + Publish to Redis     + Price Confirmation
         │                       │                       │
         └───────────────────────┼───────────────────────┘
                                 │
                         ┌───────▼────────┐
                         │     Redis      │
                         │  (Pub/Sub +    │
                         │   Key/Value)   │
                         └───────┬────────┘
                                 │
         ┌───────────────────────┼───────────────────────┐
         │                       │                       │
         ▼                       ▼                       ▼
┌─────────────────┐    ┌─────────────────┐    ┌─────────────────┐
│  Order Manager  │    │   Execution     │    │    Telegram     │
│ Position Mgmt   │    │ Instant Trigger │    │  Notifications  │
│ + Trailing SL   │    │ via Pub/Sub     │    │                 │
└─────────────────┘    └─────────────────┘    └─────────────────┘
         │                       │
         └───────────┬───────────┘
                     ▼
              ┌─────────────┐
              │  Exchange   │
              │    API      │
              └─────────────┘
```

### Data Flow Summary

1. **Volume Profile Service**: Analyzes volume distribution → Publishes VP data to Redis
2. **Watchlist Service**: Finds symbols at key VP levels → Publishes to `orderflow:symbols`
3. **Orderflow Service**: Subscribes to Binance WebSocket → Detects patterns → Publishes to `orderflow:signals:update` channel
4. **Execution Service**: Subscribes to pub/sub channel → Executes instantly → Sends Telegram notification
5. **Order Manager**: Monitors positions → Trailing SL, partial profits

---

## Volume Profile Service

### Architecture
- **Entry Point**: `cmd/service_volumeprofile/main.go`
- **Core Service**: `internal/services/volumeprofile/service.go`

### Responsibilities
- Fetch historical candle data
- Calculate volume distribution across price levels
- Identify key levels: POC, VAH, VAL
- Detect HVN (High Volume Nodes) and LVN (Low Volume Nodes)
- Publish VP data to Redis

### Key Levels

| Level | Description | Trading Use |
|-------|-------------|-------------|
| **POC** | Point of Control - highest volume price | Strong S/R, mean reversion |
| **VAH** | Value Area High - upper 70% volume boundary | Resistance zone |
| **VAL** | Value Area Low - lower 70% volume boundary | Support zone |
| **HVN** | High Volume Nodes - areas of high activity | Strong S/R zones |
| **LVN** | Low Volume Nodes - areas of low activity | Fast price movement zones |

### Redis Output
```json
{
  "symbol": "BTCUSDT",
  "poc": 65000.0,
  "vah": 66500.0,
  "val": 63500.0,
  "hvns": [{"low": 64000, "high": 65500}],
  "lvns": [{"low": 62000, "high": 62500}],
  "timestamp": "2026-04-03T10:00:00Z"
}
```

---

## Watchlist Service

### Architecture
- **Entry Point**: `cmd/service_watchlist/main.go`
- **Core Service**: `internal/services/watchlist/service.go`

### Responsibilities
- Read VP data from Redis
- Check if current price is near key VP levels
- Use 0.15% threshold for "at level" detection
- Publish qualifying symbols to `orderflow:symbols`

### Level Detection
```go
threshold := currentPrice * 0.0015  // 0.15%

if abs(currentPrice - vp.POC) <= threshold {
    return "POC"
}
if abs(currentPrice - vp.VAH) <= threshold {
    return "VAH"
}
if abs(currentPrice - vp.VAL) <= threshold {
    return "VAL"
}
// ... HVN/LVN checks
```

---

## Orderflow Service

### Architecture
- **Entry Point**: `cmd/service_orderflow/main.go`
- **Core Service**: `internal/services/orderflow/service.go`
- **WebSocket Manager**: `internal/exchange/binance_ws.go`
- **Streaming Analyzer**: `internal/core/orderflow/streaming.go`
- **Algorithms**: `internal/core/orderflow/algorithms.go`

### Responsibilities
- Subscribe to symbols from Redis
- Connect to Binance WebSocket (aggTrade stream)
- Aggregate trades into 15-second footprint candles
- Run pattern detection algorithms
- Validate with price action confirmation
- Publish signals via Redis pub/sub

### Orderflow Algorithms

| Algorithm | Detection | Signal |
|-----------|-----------|--------|
| **Delta Exhaustion** | Buying/selling pressure exhausted | Reversal |
| **Absorption** | Large orders absorbing opposing flow | Reversal |
| **Imbalance Flip** | Buy/sell imbalance reverses | Direction change |
| **Volume Spike No Progress** | High volume, no price movement | Trapped traders |
| **Stacked Imbalance Failure** | Multiple imbalances fail to move price | Reversal |
| **Zone Imbalance** | Imbalance at key VP levels | Continuation |

### Price Action Confirmation

Signals require candle confirmation:

**LONG Confirmation:**
- Bullish candle (close > open) + positive delta
- OR lower wick rejection + positive delta
- OR hammer pattern + positive delta

**SHORT Confirmation:**
- Bearish candle (close < open) + negative delta
- OR upper wick rejection + negative delta
- OR shooting star pattern + negative delta

### Configuration (`configs/scalping/service_orderflow.yaml`)
```yaml
orderflow:
  websocket:
    candle_timeframe_seconds: 15   # 15-second candles
    max_subscriptions: 150
    
  delta_exhaustion:
    enabled: true
    threshold: 0.85
    min_volume_ratio: 2.5
    
  absorption:
    enabled: true
    threshold: 3.0
    min_volume: 5000
```

### Redis Output (Pub/Sub)
```json
{
  "symbol": "BTCUSDT",
  "direction": "long",
  "orderflow": {
    "signals": ["delta_exhaustion", "absorption"],
    "score": 2.0,
    "buy_volume": 125000,
    "sell_volume": 45000,
    "delta": 80000,
    "imbalance_count": 5,
    "vp_level_type": "VAL",
    "confirmation": "price_action"
  },
  "timestamp": "2026-04-03T10:00:15Z"
}
```

---

## Execution Service

### Architecture
- **Entry Point**: `cmd/service_execution/main.go`
- **Core Service**: `internal/services/execution/service.go`
- **Notification Service**: `internal/services/notifications/service.go`

### Responsibilities
- Subscribe to `orderflow:signals:update` Redis channel (pub/sub)
- Receive signals instantly (no polling)
- Validate position limits and cooldowns
- Calculate position size based on risk
- Execute market order
- Send Telegram notification

### Ultra-Low Latency Execution
```go
// Subscribe to Redis pub/sub channel
channel := redis.BuildKey("orderflow", "signals:update")
msgChan, cleanup, _ := redis.Subscribe(ctx, channel)

for msg := range msgChan {
    // Process signal immediately
    handleRealtimeSignal(ctx, msg)
}
```

### Risk Management
```yaml
risk_management:
  max_risk_per_trade_pct: 1.0   # Max 1% account risk
  sl_pct: 0.25                   # 0.25% stop loss
  tp_pct: 0.55                   # 0.55% take profit
  leverage: 1                    # No leverage
```

### Telegram Notification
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

---

## Order Manager Service

### Architecture
- **Entry Point**: `cmd/service_order_manager/main.go`
- **Core Service**: `internal/services/order_manager/service.go`

### Responsibilities
- Monitor open positions
- Trailing stop loss management
- Partial profit taking
- Max TP payout enforcement
- Stale order cleanup

### Trailing Stop Loss
```yaml
trailing_sl:
  enabled: true
  activation_pct: 0.30    # Activate after 30% of TP distance
  swing_lookback: 5       # Candles for swing detection
```

---

## Redis Architecture

### Key/Value Storage
| Key Pattern | Purpose |
|-------------|---------|
| `quant:volumeprofile:{symbol}` | VP data (POC, VAH, VAL, HVN, LVN) |
| `quant:orderflow:symbols` | Symbols at key VP levels |
| `quant:orderflow:signals:{symbol}` | Trade signals (20s TTL) |
| `quant:trade:{pair}` | Active trade data |

### Pub/Sub Channels
| Channel | Purpose |
|---------|---------|
| `quant:orderflow:signals:update` | Real-time signal delivery |

---

## Configuration System

### Profile-Based Configuration
```
configs/
├── scalping/           # Scalping profile (15s candles, tight SL/TP)
│   ├── shared.yaml
│   ├── service_volumeprofile.yaml
│   ├── service_watchlist.yaml
│   ├── service_orderflow.yaml
│   ├── service_execution.yaml
│   └── service_order_manager.yaml
├── intraday/           # Intraday profile
└── swing/              # Swing profile
```

### Environment Variables
```bash
TRADING_PROFILE=scalping
COINDCX_API_KEY=...
COINDCX_API_SECRET=...
MAX_RISK_PER_TRADE_PCT=1.0
MAX_OPEN_POSITIONS=1

# Telegram
TELEGRAM_API_ID=...
TELEGRAM_API_HASH=...
TELEGRAM_PHONE=...
TELEGRAM_CHAT_ID=...
```

---

## Performance Metrics

### Latency
- **Signal Detection**: ~15 seconds (candle close)
- **Pub/Sub Delivery**: <10ms
- **Order Execution**: <100ms
- **Total Latency**: ~15 seconds from pattern formation

### Throughput
- **WebSocket Subscriptions**: 150 symbols
- **Trades Processed**: 5000+ per minute
- **Candles Generated**: 150 × 4 = 600 per minute (15s candles)

### Resource Usage
- **Memory**: ~200MB per service
- **CPU**: Low (event-driven)
- **Redis**: Minimal storage (20s TTL)

---

## Security

### API Security
- Environment-based credential storage
- HMAC-SHA256 request signing
- Rate limiting protection

### Risk Controls
- Max 1% account risk per trade
- Position limit enforcement
- Cooldown between trades
- Stale signal expiration (20s TTL)

---

This architecture implements a scalping-optimized trading system with Volume Profile zone detection, real-time Orderflow pattern recognition, and ultra-low latency execution via Redis pub/sub.
