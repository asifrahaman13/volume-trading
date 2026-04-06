# Orderflow Algorithms

This document describes the orderflow-based algorithms used for scalping signal generation. These algorithms analyze Binance aggTrade WebSocket data to detect trading opportunities at Volume Profile levels.

## Overview

The system uses 6 orderflow algorithms that analyze real-time trade data aggregated into 15-second footprint candles. Each algorithm detects specific market microstructure patterns.

### Data Source

- **Binance Futures WebSocket**: `aggTrade` stream
- **Candle Timeframe**: 15 seconds
- **Trade Classification**:
  - `m: true` = Buyer was maker = **SELL** (taker sold into bid)
  - `m: false` = Seller was maker = **BUY** (taker bought from ask)

### Footprint Candle Structure

```go
type FootprintCandle struct {
    Timestamp  time.Time
    Open       float64
    High       float64
    Low        float64
    Close      float64
    BuyVolume  float64      // Total buy volume
    SellVolume float64      // Total sell volume
    Delta      float64      // BuyVolume - SellVolume
    Levels     []PriceLevel // Volume at each price level
}

type PriceLevel struct {
    Price     float64
    BuyVol    float64
    SellVol   float64
    Delta     float64  // BuyVol - SellVol
}
```

---

## Algorithm 1: Delta Exhaustion

### Concept
Delta exhaustion occurs when aggressive traders (buyers or sellers) push hard but price stops responding. This indicates trapped traders and potential reversal.

### Detection Logic

**LONG Signal** (Sell Exhaustion):
```
1. Price trending DOWN (lower lows)
2. Delta strongly NEGATIVE (sellers aggressive)
3. Price STOPS making new lows
4. Candle closes with small body or bullish
= Sellers exhausted → LONG
```

**SHORT Signal** (Buy Exhaustion):
```
1. Price trending UP (higher highs)
2. Delta strongly POSITIVE (buyers aggressive)
3. Price STOPS making new highs
4. Candle closes with small body or bearish
= Buyers exhausted → SHORT
```

### Configuration

```yaml
delta_exhaustion:
  enabled: true
  threshold: 0.85           # 85% exhaustion required
  min_volume_ratio: 2.5     # 2.5x average volume
  lookback_candles: 8
```

---

## Algorithm 2: Absorption

### Concept
Absorption occurs when large limit orders absorb aggressive market orders without price moving. This indicates smart money positioning.

### Detection Logic

**LONG Signal** (Sell Absorption):
```
1. High sell volume (aggressive sellers)
2. Delta NEGATIVE (more selling)
3. But candle closes BULLISH
4. Large volume at the low of candle
= Buyers absorbing sellers → LONG
```

**SHORT Signal** (Buy Absorption):
```
1. High buy volume (aggressive buyers)
2. Delta POSITIVE (more buying)
3. But candle closes BEARISH
4. Large volume at the high of candle
= Sellers absorbing buyers → SHORT
```

### Configuration

```yaml
absorption:
  enabled: true
  threshold: 3.0            # 3x absorption ratio
  min_volume: 5000          # Minimum volume
  lookback_candles: 6
```

---

## Algorithm 3: Imbalance Flip

### Concept
Footprint imbalances show where one side dominated. A flip from buy imbalances to sell imbalances (or vice versa) indicates control changing hands.

### Imbalance Definition (Diagonal)
```
Buy Imbalance:  buyVol[N] > sellVol[N+1] * ratio
Sell Imbalance: sellVol[N] > buyVol[N-1] * ratio
```

### Detection Logic

**LONG Signal**:
```
1. Downtrend with sell imbalances
2. Buy imbalances appear
3. Confirms buyers taking control
= LONG
```

**SHORT Signal**:
```
1. Uptrend with buy imbalances
2. Sell imbalances appear
3. Confirms sellers taking control
= SHORT
```

### Configuration

```yaml
imbalance_flip:
  enabled: true
  threshold: 0.75           # 75% imbalance
  lookback_candles: 6
  min_trend_candles: 4      # Require 4 candles of trend before flip
```

---

## Algorithm 4: Volume Spike No Progress

### Concept
When there's a huge volume spike but price barely moves, it indicates absorption. Big players are accumulating/distributing.

### Detection Logic

**LONG Signal**:
```
1. Huge volume (3x+ average)
2. Small candle body
3. Price doesn't progress DOWN
4. Candle closes bullish or neutral
= Buyers absorbing → LONG
```

**SHORT Signal**:
```
1. Huge volume (3x+ average)
2. Small candle body
3. Price doesn't progress UP
4. Candle closes bearish or neutral
= Sellers absorbing → SHORT
```

### Configuration

```yaml
volume_spike_no_progress:
  enabled: true
  volume_threshold: 3.0     # 3x average volume
  price_threshold: 0.05     # Price must move less than 0.05%
  lookback_candles: 10
```

---

## Algorithm 5: Stacked Imbalance Failure

### Concept
Stacked imbalances (multiple consecutive price levels with same imbalance) are strong signals. When price fails to follow through after stacked imbalances, it indicates trapped traders.

### Detection Logic

**LONG Signal** (Stacked Sell Failure):
```
1. Stacked SELL imbalances appear (bearish signal)
2. Price does NOT go down
3. Price goes UP instead
4. Trapped sellers
= LONG
```

**SHORT Signal** (Stacked Buy Failure):
```
1. Stacked BUY imbalances appear (bullish signal)
2. Price does NOT go up
3. Price goes DOWN instead
4. Trapped buyers
= SHORT
```

### Configuration

```yaml
stacked_imbalance_failure:
  enabled: true
  min_stack: 4              # 4 stacked imbalances required
  failure_threshold: 0.4    # Stricter failure detection
  failure_candles: 3
```

---

## Algorithm 6: Zone Imbalance

### Concept
Imbalance at key price zones (Volume Profile levels) indicates strong directional pressure.

### Detection Logic

**LONG Signal**:
```
1. Price at support zone (VAL, HVN bottom)
2. Buy imbalance detected
3. Confirms buyers defending zone
= LONG
```

**SHORT Signal**:
```
1. Price at resistance zone (VAH, HVN top)
2. Sell imbalance detected
3. Confirms sellers defending zone
= SHORT
```

### Configuration

```yaml
zone_imbalance:
  enabled: true
  threshold: 2.0            # 2x imbalance ratio
  zone_width: 0.001         # 0.1% zone width
  lookback_candles: 4
```

---

## Price Action Confirmation

All signals require **price action confirmation** before triggering. The current candle must confirm the signal direction.

### LONG Confirmation
```go
// Any of these conditions:
1. Bullish candle (close > open) + positive delta
2. Lower wick rejection (wick > 30% of body) + positive delta
3. Hammer pattern (small body, large lower wick) + positive delta
```

### SHORT Confirmation
```go
// Any of these conditions:
1. Bearish candle (close < open) + negative delta
2. Upper wick rejection (wick > 30% of body) + negative delta
3. Shooting star pattern (small body, large upper wick) + negative delta
```

---

## Signal Flow

```
1. Candle closes (every 15 seconds)
2. Pattern detection runs on all algorithms
3. If pattern detected → check price action confirmation
4. If confirmed → emit signal via callback
5. Signal published to Redis pub/sub
6. Execution service receives and executes
```

---

## Configuration Example

```yaml
orderflow:
  enabled: true
  confirmation_mode: "any"      # Any signal + confirmation triggers
  lookback_candles: 20
  min_combined_score: 1.0       # 1 signal is enough if confirmed
  
  websocket:
    enabled: true
    endpoint: "wss://fstream.binance.com/stream"
    max_subscriptions: 150
    candle_timeframe_seconds: 15
    
  delta_exhaustion:
    enabled: true
    threshold: 0.85
    min_volume_ratio: 2.5
    lookback_candles: 8
    
  absorption:
    enabled: true
    threshold: 3.0
    min_volume: 5000
    lookback_candles: 6
    
  imbalance_flip:
    enabled: true
    threshold: 0.75
    lookback_candles: 6
    min_trend_candles: 4
    
  volume_spike_no_progress:
    enabled: true
    volume_threshold: 3.0
    price_threshold: 0.05
    lookback_candles: 10
    
  stacked_imbalance_failure:
    enabled: true
    min_stack: 4
    failure_threshold: 0.4
    failure_candles: 3
    
  zone_imbalance:
    enabled: true
    threshold: 2.0
    zone_width: 0.001
    lookback_candles: 4
```

---

## Summary

| Algorithm | What It Detects | Signal Type |
|-----------|-----------------|-------------|
| Delta Exhaustion | Trapped aggressive traders | Reversal |
| Absorption | Smart money absorbing | Reversal |
| Imbalance Flip | Control changing hands | Reversal |
| Volume Spike No Progress | Hidden absorption | Reversal |
| Stacked Imbalance Failure | Trapped breakout traders | Reversal |
| Zone Imbalance | Directional pressure at key levels | Continuation |

**Key Points**:
- All algorithms run on 15-second candles
- Signals require price action confirmation
- Signals are published via Redis pub/sub for instant execution
- TTL is 20 seconds (stale signals expire)
