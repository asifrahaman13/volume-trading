# WebSocket-Based Orderflow Architecture

## Status: IMPLEMENTED

This document describes the WebSocket-based orderflow architecture for real-time trade signal detection.

## Previous State (REST API)

```
┌─────────────────┐     ┌──────────────────┐     ┌─────────────────┐
│  Watchlist      │────▶│  Binance REST    │────▶│  Analyze        │
│  Service        │     │  /aggTrades      │     │  Orderflow      │
│  (every 4min)   │     │  (2 req/s)       │     │  (batch)        │
└─────────────────┘     └──────────────────┘     └─────────────────┘
```

**Problems (now solved):**
1. **Latency**: REST polling means we see trades 4+ minutes late
2. **Rate Limits**: Limited to 2-10 req/s, can't scale to many symbols
3. **Missed Signals**: Fast orderflow patterns (absorption, delta flip) happen in seconds
4. **Inefficient**: Fetching historical data repeatedly when we only need real-time

## Current Architecture (WebSocket)

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                           WATCHLIST SERVICE                                  │
│  ┌─────────────────┐                                                        │
│  │ Volume Profile  │  Runs every 60s, identifies symbols at key levels      │
│  │ Filter          │  (VAH, VAL, POC, HVN edges)                            │
│  └────────┬────────┘                                                        │
│           │                                                                  │
│           ▼                                                                  │
│  ┌─────────────────┐     ┌──────────────────┐     ┌─────────────────┐      │
│  │ WebSocket       │────▶│  Binance WS      │────▶│  Orderflow      │      │
│  │ Manager         │     │  aggTrade stream │     │  Analyzer       │      │
│  │ (dynamic subs)  │     │  (real-time)     │     │  (per-symbol)   │      │
│  └─────────────────┘     └──────────────────┘     └────────┬────────┘      │
│                                                             │               │
│                                                             ▼               │
│                                                    ┌─────────────────┐      │
│                                                    │  Redis Cache    │      │
│                                                    │  (signals+data) │      │
│                                                    └─────────────────┘      │
└─────────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────────┐
│                           EXECUTION SERVICE                                  │
│  ┌─────────────────┐     ┌──────────────────┐     ┌─────────────────┐      │
│  │ Redis           │────▶│  Signal          │────▶│  Order          │      │
│  │ Subscriber      │     │  Validator       │     │  Executor       │      │
│  └─────────────────┘     └──────────────────┘     └─────────────────┘      │
└─────────────────────────────────────────────────────────────────────────────┘
```

## Component Design

### 1. WebSocket Manager

Manages dynamic subscriptions based on which symbols are at key VP levels.

```go
type WebSocketManager struct {
    conn           *websocket.Conn
    subscriptions  map[string]*SymbolSubscription  // symbol -> subscription
    mu             sync.RWMutex
    
    // Callbacks
    onTrade        func(symbol string, trade AggTrade)
    onSignal       func(symbol string, signal OrderflowSignal)
}

type SymbolSubscription struct {
    Symbol       string
    VPLevelType  string        // VAH, VAL, POC, HVN_TOP, etc.
    SubscribedAt time.Time
    ExpiresAt    time.Time     // Auto-unsubscribe after TTL
    Analyzer     *SymbolAnalyzer
}
```

**Key Features:**
- **Dynamic Subscribe/Unsubscribe**: Only subscribe to symbols currently at key levels
- **Auto-Expiry**: Unsubscribe after TTL (e.g., 10 minutes) if symbol moves away from level
- **Reconnection**: Auto-reconnect with exponential backoff
- **Combined Stream**: Use Binance combined stream for multiple symbols

### 2. Per-Symbol Orderflow Analyzer

Each subscribed symbol gets its own analyzer that maintains state.

```go
type SymbolAnalyzer struct {
    Symbol        string
    VPLevel       VPLevelInfo
    
    // Rolling window of trades (last N minutes)
    trades        *RingBuffer[AggTrade]
    
    // Aggregated candles (built from trades)
    candles       []FootprintCandle
    currentCandle *FootprintCandle
    
    // State for pattern detection
    lastDelta     float64
    lastVolume    float64
    imbalanceStack int
    
    // Output
    signals       chan OrderflowSignal
}
```

**Processing Flow:**
1. Receive aggTrade from WebSocket
2. Update current candle (aggregate by timeframe, e.g., 1m or 5m)
3. On candle close, run pattern detection
4. If pattern detected, emit signal to Redis

### 3. Redis Data Structure

```
# Active subscriptions (for monitoring/debugging)
quant_go:{exchange}:ws:subscriptions -> SET of symbols

# Per-symbol orderflow data (for frontend/history)
quant_go:{exchange}:orderflow:{symbol}:candles -> LIST of FootprintCandle (last 20)
quant_go:{exchange}:orderflow:{symbol}:trades -> LIST of AggTrade (last 1000)

# Signals (for execution service)
quant_go:{exchange}:orderflow:{symbol}:signal -> OrderflowSignal (TTL: 60s)

# Signal stream (pub/sub for real-time)
quant_go:{exchange}:orderflow:signals -> PUBSUB channel
```

**TTLs:**
- Candles: 1 hour
- Trades: 10 minutes
- Signals: 60 seconds (short-lived, must act fast)

### 4. Binance WebSocket Details

**Endpoint:** `wss://fstream.binance.com/stream`

**Combined Stream Format:**
```
wss://fstream.binance.com/stream?streams=btcusdt@aggTrade/ethusdt@aggTrade/...
```

**Limits:**
- Max 200 streams per connection
- Max 5 connections per IP
- Messages: ~10-100/second per active symbol

**Message Format:**
```json
{
  "stream": "btcusdt@aggTrade",
  "data": {
    "e": "aggTrade",
    "E": 1672515782136,
    "s": "BTCUSDT",
    "a": 123456789,
    "p": "16500.00",
    "q": "0.500",
    "f": 100,
    "l": 105,
    "T": 1672515782136,
    "m": true
  }
}
```

## Implementation Phases

### Phase 1: WebSocket Infrastructure
- [ ] Create WebSocket connection manager with reconnection logic
- [ ] Implement dynamic subscribe/unsubscribe
- [ ] Add connection health monitoring
- [ ] Unit tests for connection handling

### Phase 2: Real-Time Aggregation
- [ ] Build FootprintCandle from aggTrade stream
- [ ] Implement rolling window for trades
- [ ] Handle candle boundaries (timeframe alignment)
- [ ] Persist to Redis

### Phase 3: Pattern Detection
- [ ] Port existing algorithms to streaming mode
- [ ] Add state management for multi-candle patterns
- [ ] Implement signal emission
- [ ] Add signal deduplication

### Phase 4: Integration
- [ ] Connect to Volume Profile filter output
- [ ] Wire up execution service to consume signals
- [ ] Add monitoring/metrics
- [ ] Load testing

## Comparison: REST vs WebSocket

| Aspect | REST (Current) | WebSocket (Proposed) |
|--------|---------------|---------------------|
| Latency | 4+ minutes | < 1 second |
| Rate Limits | 2-10 req/s | 200 streams/conn |
| Scalability | ~50 symbols | ~200 symbols |
| Data Freshness | Historical | Real-time |
| Pattern Detection | Batch (delayed) | Streaming (instant) |
| Resource Usage | High (repeated fetches) | Low (push-based) |
| Complexity | Simple | Higher |
| Reliability | High (stateless) | Medium (connection mgmt) |

## Hybrid Approach (Recommended)

Keep **both** REST and WebSocket:

1. **REST API** (keep existing):
   - Historical data reconstruction
   - Frontend chart data
   - Backfill on WebSocket reconnection
   - Fallback when WebSocket fails

2. **WebSocket** (new):
   - Real-time orderflow for symbols at key levels
   - Signal generation for execution
   - Live footprint updates

## Configuration

```yaml
orderflow:
  enabled: true
  
  # REST API (for history/frontend)
  rest:
    enabled: true
    rate_limit: 2  # req/s
    
  # WebSocket (for real-time signals)
  websocket:
    enabled: true
    endpoint: "wss://fstream.binance.com/stream"
    max_subscriptions: 150  # Leave headroom below 200 limit
    subscription_ttl: 600   # 10 minutes
    reconnect_delay: 5s
    reconnect_max_delay: 60s
    
  # Candle aggregation
  candle_timeframe: 1m     # Faster for scalping
  lookback_candles: 20
  
  # Redis
  redis:
    candle_ttl: 3600       # 1 hour
    trade_ttl: 600         # 10 minutes
    signal_ttl: 60         # 1 minute
```

## Signal Flow Example

```
1. VP Service identifies BTCUSDT at VAH (resistance)
   └─▶ Publishes to Redis: quant_go:coindcx:vp:at_level:BTCUSDT = "VAH"

2. WebSocket Manager sees BTCUSDT at level
   └─▶ Subscribes to btcusdt@aggTrade stream

3. Trades flow in real-time:
   └─▶ SymbolAnalyzer aggregates into 1m candles
   └─▶ On candle close, runs pattern detection

4. Pattern detected: Delta Exhaustion (bearish) at VAH
   └─▶ Signal emitted to Redis:
       - quant_go:coindcx:orderflow:BTCUSDT:signal = {direction: SHORT, score: 2.5, ...}
       - PUBLISH quant_go:coindcx:orderflow:signals "BTCUSDT:SHORT:delta_exhaustion"

5. Execution Service receives signal via SUBSCRIBE
   └─▶ Validates signal (still at level? position limits?)
   └─▶ Executes SHORT entry

6. After 10 minutes, BTCUSDT moves away from VAH
   └─▶ VP Service removes from at_level set
   └─▶ WebSocket Manager unsubscribes from btcusdt@aggTrade
```

## Questions to Resolve

1. **Candle Timeframe**: 1m for faster signals or 5m for less noise?
2. **Subscription TTL**: How long to monitor a symbol at a level?
3. **Signal Deduplication**: How to avoid repeated signals for same setup?
4. **Backpressure**: What if signals come faster than execution can handle?
5. **Multi-Exchange**: How to handle different exchanges with different WS APIs?

## Next Steps

1. Review this design and provide feedback
2. Decide on Phase 1 scope
3. Create detailed implementation tasks
