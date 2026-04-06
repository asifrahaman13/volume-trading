# Trading System Overview

**Quantitative trading system using Volume Profile analysis and real-time Orderflow pattern detection for cryptocurrency futures scalping.**

---

## Documentation Index

| Document | Description |
|----------|-------------|
| [Overview](./overview.md) | System architecture and core trading principles (this file) |
| [Architecture](./architecture.md) | Service communication and data flow |
| [Configuration](./configuration.md) | Complete configuration reference |
| [Trading Profiles](./trading-profiles.md) | Profile-specific settings |

---

## System Architecture

**Trading Strategy**: Volume Profile Zones + Real-time Orderflow Confirmation

```
Volume Profile Analysis:           Orderflow Detection:              Execution:
├── POC (Point of Control)    →   ├── Delta Exhaustion          →   ├── Pub/Sub Signal
├── VAH (Value Area High)     →   ├── Absorption                →   ├── Instant Execution
├── VAL (Value Area Low)      →   ├── Imbalance Flip            →   ├── Market Order
├── HVN (High Volume Nodes)   →   ├── Volume Spike No Progress  →   └── Telegram Notify
└── LVN (Low Volume Nodes)    →   ├── Stacked Imbalance Failure →   
                                  └── Zone Imbalance            →   
```

### Core Trading Principles

- **Volume Profile Context**: Trade at key VP levels (POC, VAH, VAL, HVN, LVN)
- **Orderflow Confirmation**: Real-time pattern detection on 15-second candles
- **Price Action Validation**: Candle structure must confirm signal direction
- **Ultra-Low Latency**: Redis pub/sub for instant signal delivery
- **Risk Management**: Fixed SL/TP percentages (0.25% SL, 0.55% TP = 2.2 R:R)

---

## Service Overview

### Volume Profile Service

Analyzes volume distribution to identify key price levels.

- **POC**: Price with highest traded volume (mean reversion level)
- **VAH/VAL**: Value area boundaries (70% of volume)
- **HVN**: High volume nodes (strong S/R)
- **LVN**: Low volume nodes (fast price movement areas)

### Watchlist Service

Monitors symbols and identifies those at key VP levels.

- Checks if current price is near POC, VAH, VAL, HVN, or LVN
- Publishes qualifying symbols to Redis for orderflow monitoring
- Uses 0.15% threshold for "at level" detection

### Orderflow Service

Real-time WebSocket orderflow analysis.

- Subscribes to Binance aggTrade stream
- Aggregates trades into 15-second footprint candles
- Runs 6 pattern detection algorithms
- Requires price action confirmation
- Publishes signals via Redis pub/sub

### Execution Service

Instant trade execution via pub/sub subscription.

- Subscribes to `orderflow:signals:update` channel
- Executes trades immediately on signal receipt
- Calculates position size based on risk parameters
- Sends Telegram notification with full trade details

### Order Manager Service

Position management and exits.

- Monitors open positions
- Trailing stop loss management
- Partial profit taking
- Max TP payout enforcement

---

## Orderflow Algorithms

| Algorithm | Detection | Signal |
|-----------|-----------|--------|
| **Delta Exhaustion** | Buying/selling pressure exhausted after strong move | Reversal |
| **Absorption** | Large orders absorbing opposing flow (hidden liquidity) | Reversal |
| **Imbalance Flip** | Buy/sell imbalance reverses direction | Direction change |
| **Volume Spike No Progress** | High volume but price doesn't move | Trapped traders reversal |
| **Stacked Imbalance Failure** | Multiple consecutive imbalances fail to move price | Reversal |
| **Zone Imbalance** | Imbalance at key VP price zone | Continuation |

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

---

## Data Flow

```
1. Volume Profile Service
   └── Analyzes volume distribution
   └── Publishes VP data to Redis (POC, VAH, VAL, HVN, LVN)

2. Watchlist Service
   └── Reads VP data from Redis
   └── Checks which symbols are at key levels
   └── Publishes to Redis: orderflow:symbols

3. Orderflow Service
   └── Reads symbols from Redis
   └── Subscribes to Binance WebSocket (aggTrade)
   └── Aggregates into 15-second candles
   └── Detects patterns + confirms with price action
   └── Publishes to Redis channel: orderflow:signals:update

4. Execution Service
   └── Subscribes to Redis pub/sub channel
   └── Receives signal instantly
   └── Executes market order
   └── Sends Telegram notification
```

---

## Configuration

### Key Settings

```yaml
# Orderflow (configs/scalping/service_orderflow.yaml)
orderflow:
  websocket:
    candle_timeframe_seconds: 15   # Fast 15-second candles
    max_subscriptions: 150         # Max symbols to monitor
    
  delta_exhaustion:
    enabled: true
    threshold: 0.85
    
  absorption:
    enabled: true
    threshold: 3.0

# Execution (configs/scalping/service_execution.yaml)
risk_management:
  sl_pct: 0.25      # 0.25% stop loss
  tp_pct: 0.55      # 0.55% take profit
  leverage: 1       # No leverage
```

### Signal TTL

- **20 seconds**: Signals expire quickly (scalping context)
- Stale signals are not executed

---

## Technical Implementation

### Core Files

| File | Description |
|------|-------------|
| `internal/core/orderflow/algorithms.go` | 6 orderflow detection algorithms |
| `internal/core/orderflow/streaming.go` | Real-time candle aggregation and pattern detection |
| `internal/core/orderflow/ws_service.go` | WebSocket management and signal emission |
| `internal/services/orderflow/service.go` | Orderflow service orchestration |
| `internal/services/execution/service.go` | Pub/sub execution with Telegram notifications |
| `internal/services/watchlist/service.go` | VP level detection and symbol publishing |

### Models

| File | Description |
|------|-------------|
| `internal/models/orderflow.go` | FootprintCandle, OrderflowSignal, CombinedOrderflowSignal |
| `internal/models/cache.go` | WatchlistCacheData, WatchlistOrderflowData |
| `internal/models/notification.go` | TradeNotification with orderflow details |

---

## Related Documentation

- [Architecture](./architecture.md) - Detailed service architecture
- [Configuration](./configuration.md) - Full configuration reference
- [Trading Profiles](./trading-profiles.md) - Scalping/Intraday/Swing profiles
