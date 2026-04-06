# Quant Trading System

A Go-based **quantitative trading engine** for cryptocurrency futures, featuring Volume Profile analysis, real-time Orderflow pattern detection, and ultra-low latency execution via Redis pub/sub.

## 🚀 Strategy Overview

**Volume Profile Zone Detection → Real-time Orderflow Analysis → Instant Execution**

```
Volume Profile Service → Watchlist Service → Orderflow Service → Execution Service
        ↓                       ↓                    ↓                    ↓
   VP Analysis            Symbol Selection      WebSocket Trades      Pub/Sub Trigger
   (POC, VAH, VAL)       (At Key Levels)       Pattern Detection     Market Orders
        ↓                       ↓                    ↓                    ↓
   HVN/LVN Zones         Publish to Redis      15s Candles          Telegram Notify
```

### Core Services

| Service | Purpose |
|---------|---------|
| **Volume Profile** | Analyzes volume distribution, identifies POC, VAH, VAL, HVN, LVN zones |
| **Watchlist** | Monitors symbols at key VP levels, publishes candidates to Redis |
| **Orderflow** | Real-time WebSocket orderflow analysis, pattern detection, signal generation |
| **Execution** | Subscribes to signals via pub/sub, executes trades with minimal latency |
| **Order Manager** | Position management, trailing stops, partial profits |
| **Web Server** | Dashboard, charts, API endpoints |

---

## Volume Profile Analysis

The system uses **Volume Profile** to identify key price levels:

| Level | Description | Trading Use |
|-------|-------------|-------------|
| **POC** | Point of Control - highest volume price | Strong S/R, mean reversion |
| **VAH** | Value Area High - upper 70% volume boundary | Resistance zone |
| **VAL** | Value Area Low - lower 70% volume boundary | Support zone |
| **HVN** | High Volume Nodes - areas of high activity | Strong S/R zones |
| **LVN** | Low Volume Nodes - areas of low activity | Fast price movement zones |

---

## Orderflow Algorithms

Real-time pattern detection on 15-second candles:

| Algorithm | What it Detects | Signal |
|-----------|-----------------|--------|
| **Delta Exhaustion** | Buying/selling pressure exhausted | Reversal |
| **Absorption** | Large orders absorbing opposing flow | Reversal |
| **Imbalance Flip** | Buy/sell imbalance reverses | Direction change |
| **Volume Spike No Progress** | High volume, no price movement | Trapped traders |
| **Stacked Imbalance Failure** | Multiple imbalances fail to move price | Reversal |
| **Zone Imbalance** | Imbalance at key VP levels | Continuation |

### Confirmation

Signals require **price action confirmation**:
- **LONG**: Bullish candle + positive delta, or hammer pattern
- **SHORT**: Bearish candle + negative delta, or shooting star pattern

---

## Architecture

```
┌─────────────────┐     ┌─────────────────┐     ┌─────────────────┐
│ Volume Profile  │────▶│    Watchlist    │────▶│    Orderflow    │
│ POC/VAH/VAL/HVN │     │ Symbol Selection│     │ WebSocket Trades│
└─────────────────┘     └─────────────────┘     └─────────────────┘
                                                         │
                              Redis Pub/Sub              │
                        ┌────────────────────────────────┘
                        ▼
┌─────────────────┐     ┌─────────────────┐     ┌─────────────────┐
│  Order Manager  │◀────│   Execution     │◀────│     Redis       │
│ Position Mgmt   │     │ Ultra-Low Latency│    │  (Pub/Sub)      │
└─────────────────┘     └─────────────────┘     └─────────────────┘
         │                       │
         └───────────┬───────────┘
                     ▼
              ┌─────────────┐
              │  Exchange   │
              │    API      │
              └─────────────┘
                     │
                     ▼
              ┌─────────────┐
              │  Telegram   │
              │ Notifications│
              └─────────────┘
```

### Data Flow

1. **Volume Profile Service**: Analyzes volume distribution → Publishes VP data to Redis
2. **Watchlist Service**: Finds symbols at key VP levels → Publishes to `orderflow:symbols`
3. **Orderflow Service**: Subscribes to Binance WebSocket → Detects patterns → Publishes to `orderflow:signals:update`
4. **Execution Service**: Subscribes to signals via pub/sub → Executes instantly → Sends Telegram notification

---

## Quick Start

### Option 1: Docker (Recommended)

```bash
# Clone and setup
git clone <repo-url>
cd quant-trading

# Create .env file
cat > .env << EOF
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret
TRADING_PROFILE=scalping

# Telegram (optional)
TELEGRAM_API_ID=your_api_id
TELEGRAM_API_HASH=your_api_hash
TELEGRAM_PHONE=+1234567890
TELEGRAM_CHAT_ID=-100xxxxxxxxxx
EOF

# Start all services
docker compose up -d
```

### Option 2: Manual Setup

```bash
# Start Redis
docker run -d --name redis -p 6379:6379 redis:alpine

# Run services (in separate terminals)
make volumeprofile  # Volume Profile analysis
make watchlist      # Symbol selection at VP levels
make orderflow      # Real-time orderflow detection
make execution      # Trade execution (pub/sub)
make order-manager  # Position management
make server         # Web Server (http://localhost:3000)
```

---

## Configuration

### Orderflow Settings (`configs/scalping/service_orderflow.yaml`)

```yaml
orderflow:
  websocket:
    candle_timeframe_seconds: 15   # 15-second candles for fast signals
    max_subscriptions: 150         # Max symbols to monitor
    
  # Pattern thresholds
  delta_exhaustion:
    enabled: true
    threshold: 0.85
    min_volume_ratio: 2.5
    
  absorption:
    enabled: true
    threshold: 3.0
    min_volume: 5000
    
  stacked_imbalance_failure:
    enabled: true
    min_stack: 4
```

### Risk Management

```yaml
risk_management:
  max_risk_per_trade_pct: 1.0   # Max 1% account risk per trade
  sl_pct: 0.25                   # 0.25% stop loss
  tp_pct: 0.55                   # 0.55% take profit (2.2 R:R)
```

---

## Key Features

### ✅ Volume Profile Analysis
- **POC/VAH/VAL**: Key levels from volume distribution
- **HVN/LVN**: High and low volume nodes
- **Dynamic Zones**: Support/resistance from volume clusters

### ✅ Real-time Orderflow
- **WebSocket Streaming**: Direct Binance aggTrade feed
- **15-second Candles**: Fast pattern detection
- **6 Algorithms**: Delta exhaustion, absorption, imbalance flip, etc.
- **Price Confirmation**: Candle structure validates signals

### ✅ Ultra-Low Latency Execution
- **Redis Pub/Sub**: Instant signal delivery
- **No Polling**: Execution triggers immediately on signal
- **20-second TTL**: Stale signals auto-expire

### ✅ Telegram Notifications
- **Trade Alerts**: Entry, SL, TP, position size
- **Orderflow Data**: Algorithm, delta, volume, imbalances
- **VP Context**: Which level triggered the trade

---

## Makefile Commands

```bash
# Services
make volumeprofile  # Run Volume Profile Service
make watchlist      # Run Watchlist Service
make orderflow      # Run Orderflow Service
make execution      # Run Execution Service
make order-manager  # Run Order Manager
make server         # Run Web Server

# Shortcuts
make vp    # Volume Profile
make wl    # Watchlist
make of    # Orderflow
make exec  # Execution
make om    # Order Manager

# Development
make build  # Build all services
make test   # Run tests
```

Run `make help` for all available commands.

---

## Environment Variables

```bash
# Required - Exchange
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret

# Trading Profile
TRADING_PROFILE=scalping   # scalping, intraday, or swing

# Risk Management
MAX_RISK_PER_TRADE_PCT=1.0  # Max 1% risk per trade
MAX_OPEN_POSITIONS=1        # Max concurrent positions

# Telegram Notifications (optional)
TELEGRAM_API_ID=your_api_id
TELEGRAM_API_HASH=your_api_hash
TELEGRAM_PHONE=+1234567890
TELEGRAM_CHAT_ID=-100xxxxxxxxxx

# Redis
REDIS_HOST=localhost
REDIS_PORT=6379
```

---

## Web Dashboard

Access at `http://localhost:3000`:

- **`/`** - Dashboard overview
- **`/chart?symbol=BTCUSDT`** - Interactive chart with VP levels
- **`/trades`** - Trade history
- **`/docs`** - API documentation (Swagger)

---

## Prerequisites

- **Go**: 1.21+
- **Docker**: For containerized deployment
- **Redis**: For service communication and pub/sub
- **Exchange Account**: With futures trading enabled

---

## License

MIT License - See [LICENSE](LICENSE) for details.
