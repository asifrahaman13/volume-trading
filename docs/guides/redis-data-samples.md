# Redis Data Samples

This document provides sample data structures stored in Redis by each service. Understanding these structures helps with debugging, monitoring, and building integrations.

---

## Key Naming Convention

All services use a consistent key pattern:
```
{prefix}:{exchange}:{data_type}:{identifier}
```

- **prefix**: `quant_go` (configurable in `shared.yaml`)
- **exchange**: `coindcx` (lowercase exchange name)
- **data_type**: Service-specific (e.g., `direction`, `liquidation`, `watchlist`, `trade`)
- **identifier**: Usually the symbol (e.g., `BTCUSDT`) or position ID

---

## 1. Direction Service

**Key Pattern:** `quant_go:coindcx:direction:{SYMBOL}`

**Example Key:** `quant_go:coindcx:direction:BTCUSDT`

**Sample Data:**
```json
{
  "symbol": "BTCUSDT",
  "direction": "bearish",
  "timestamp": "2026-03-15T08:30:00Z",
  "timeframe": "4h",
  "candles_analyzed": 186,
  "raw_highs": [
    {"index": 45, "price": 68500.00},
    {"index": 78, "price": 69200.00},
    {"index": 112, "price": 67800.00},
    {"index": 156, "price": 66500.00}
  ],
  "raw_lows": [
    {"index": 32, "price": 64200.00},
    {"index": 67, "price": 65100.00},
    {"index": 98, "price": 63800.00},
    {"index": 145, "price": 62500.00}
  ],
  "filtered_highs": [
    {"index": 78, "price": 69200.00},
    {"index": 156, "price": 66500.00}
  ],
  "filtered_lows": [
    {"index": 98, "price": 63800.00},
    {"index": 145, "price": 62500.00}
  ],
  "last_candle": {
    "open": 65800.00,
    "high": 66100.00,
    "low": 65500.00,
    "close": 65700.00,
    "timestamp": "2026-03-15T08:00:00Z"
  },
  "htf_choch_result": {
    "has_choch": true,
    "previous_direction": "bullish",
    "new_direction": "bearish",
    "extreme_swing_point": {"index": 78, "price": 69200.00},
    "previous_swing_point": {"index": 67, "price": 65100.00},
    "broken_swing_point": {"index": 67, "price": 65100.00},
    "break_candle_idx": 95,
    "break_price": 64900.00,
    "liquidation_origin": 69200.00
  }
}
```

**TTL:** Configurable via `redis.direction_ttl`

---

## 2. Liquidation Service

**Key Pattern:** `quant_go:coindcx:liquidation:{SYMBOL}`

**Example Key:** `quant_go:coindcx:liquidation:ETHUSDT`

**Sample Data:**
```json
{
  "symbol": "ETHUSDT",
  "direction": "bullish",
  "timestamp": "2026-03-15T08:35:00Z",
  "timeframe": "4h",
  "service_version": "v3.5",
  "current_price": 3450.50,
  "liquidation_zones": [
    {
      "type": "support",
      "origin": "htf_order_block",
      "low": 3280.00,
      "high": 3320.00,
      "strength": 0.82,
      "candle_idx": 142
    },
    {
      "type": "support",
      "origin": "htf_fvg",
      "low": 3350.00,
      "high": 3380.00,
      "gap_size_atr_pct": 0.45
    },
    {
      "type": "support",
      "origin": "ote_fib",
      "low": 3310.00,
      "high": 3360.00,
      "fibonacci_level": 0.618
    }
  ],
  "fvg_zones": [
    {
      "gap_top": 3380.00,
      "gap_bottom": 3350.00,
      "fvg_type": "bullish",
      "candle_idx": 158,
      "gap_size": 30.00,
      "atr": 65.50
    }
  ],
  "nearest_support": {
    "type": "support",
    "distance": 70.50,
    "distance_pct": 2.04,
    "zone_low": 3350.00,
    "zone_high": 3380.00
  },
  "nearest_resistance": {
    "type": "resistance",
    "distance": 149.50,
    "distance_pct": 4.33,
    "zone_low": 3580.00,
    "zone_high": 3620.00
  },
  "liquidity_targets": {
    "sell_side_liquidity": [
      {"price": 3580.00, "type": "swing_high", "index": 134},
      {"price": 3720.00, "type": "swing_high", "index": 98}
    ],
    "buy_side_liquidity": [
      {"price": 3280.00, "type": "swing_low", "index": 145},
      {"price": 3150.00, "type": "swing_low", "index": 112}
    ]
  },
  "locked": false,
  "manual_override": false
}
```

**TTL:** Configurable via `redis.liquidation_ttl`

---

## 3. Watchlist Service

**Key Pattern:** `quant_go:coindcx:watchlist:{SYMBOL}`

**Example Key:** `quant_go:coindcx:watchlist:XRPUSDT`

**Sample Data:**
```json
{
  "symbol": "XRPUSDT",
  "direction": "long",
  "market_structure": "bullish",
  "timestamp": "2026-03-15T08:40:00Z",
  "expires_at": "2026-03-15T20:40:00Z",
  "timeframe": "5m",
  "zone": {
    "low": 0.5820,
    "high": 0.5880,
    "type": "support",
    "zone_idx": 0
  },
  "choch": {
    "has_choch": true,
    "choch_type": "bullish",
    "break_candle_idx": 245,
    "break_price": 0.5750,
    "protected_swing": {
      "index": 198,
      "price": 0.5680
    },
    "extreme_swing": {
      "index": 156,
      "price": 0.5520
    },
    "confirmation": {
      "type": "higher_low",
      "confirmed": true,
      "swing_idx": 267,
      "swing_price": 0.5720
    }
  },
  "fvgs": [
    {
      "gap_top": 0.5860,
      "gap_bottom": 0.5830,
      "fvg_candle_idx": 278,
      "fvg_type": "bullish",
      "entry_price": 0.5848,
      "stop_loss": 0.5670,
      "gap_size": 0.0030,
      "atr": 0.0085,
      "timestamp": "2026-03-15T08:35:00Z",
      "refined_top": 0.5860,
      "refined_bottom": 0.5835
    }
  ],
  "order_blocks": [
    {
      "high": 0.5850,
      "low": 0.5820,
      "open": 0.5845,
      "close": 0.5825,
      "candle_idx": 265,
      "ob_type": "bullish",
      "entry_price": 0.5835,
      "stop_loss": 0.5670,
      "displacement": 0.0120,
      "timestamp": "2026-03-15T08:20:00Z"
    }
  ],
  "liquidity_targets": {
    "sell_side_liquidity": [
      {"price": 0.6050, "type": "swing_high", "index": 134}
    ],
    "buy_side_liquidity": [
      {"price": 0.5520, "type": "swing_low", "index": 156}
    ]
  }
}
```

**TTL:** Based on `expires_at` field

---

## 4. Execution Service - Trade Data

**Key Pattern:** `quant_go:coindcx:trade:{PAIR}`

**Example Key:** `quant_go:coindcx:trade:B-XRP_USDT`

**Sample Data:**
```json
{
  "pair": "B-XRP_USDT",
  "symbol": "XRPUSDT",
  "exchange": "coindcx",
  "order_id": "ord_abc123def456",
  "side": "buy",
  "direction": "long",
  "entry": 0.5848,
  "quantity": 150.0,
  "original_sl": 0.5670,
  "original_tp": 0.6050,
  "original_sl_distance_pct": 3.04,
  "entry_zone_type": "fvg",
  "confirmation_type": "bullish_engulfing",
  "created_at": "2026-03-15T08:42:15Z"
}
```

**TTL:** None (persists until trade is closed)

---

## 5. Execution Service - Cooldown

**Key Pattern:** `quant_go:coindcx:watcher_cooldown:{SYMBOL}`

**Example Key:** `quant_go:coindcx:watcher_cooldown:XRPUSDT`

**Sample Data:**
```
"2026-03-15T08:42:15Z"
```

**TTL:** Configurable cooldown duration (e.g., 4 hours)

---

## 6. Order Manager - Partial Profit State

**Key Pattern:** `quant_go:coindcx:partial_profit:{POSITION_ID}`

**Example Key:** `quant_go:coindcx:partial_profit:pos_789xyz`

**Sample Data:**
```json
{
  "position_id": "pos_789xyz",
  "symbol": "XRPUSDT",
  "tiers_executed": [0, 1],
  "total_closed": 75.0,
  "original_qty": 150.0,
  "last_update_time": "2026-03-15T10:15:30Z"
}
```

**TTL:** 7 days

---

## 7. Server - Trade History Cache

**Key Pattern:** `quant_go:cache:trade_history`

**Sample Data:**
```json
{
  "trades": [
    {
      "pair": "B-XRP_USDT",
      "symbol": "XRPUSDT",
      "side": "LONG",
      "entry_price": 0.5848,
      "exit_price": 0.6020,
      "quantity": 150.0,
      "entry_value": 87.72,
      "exit_value": 90.30,
      "pnl": 2.58,
      "pnl_percent": 2.94,
      "fees": 0.18,
      "net_pnl": 2.40,
      "result": "WIN",
      "exit_reason": "Take Profit",
      "entry_time": 1710495735000,
      "exit_time": 1710502935000,
      "duration": "2h",
      "is_partial": false
    }
  ],
  "positions": [
    {
      "pair": "B-XRP_USDT",
      "symbol": "XRPUSDT",
      "side": "LONG",
      "entry_price": 0.5848,
      "entry_time": 1710495735000,
      "exit_time": 1710502935000,
      "total_pnl": 2.58,
      "total_fees": 0.18,
      "net_pnl": 2.40,
      "result": "WIN",
      "trade_count": 1,
      "duration": "2h",
      "exit_reason": "Take Profit"
    }
  ],
  "stats": {
    "total_trades": 45,
    "total_positions": 38,
    "partial_count": 7,
    "wins": 24,
    "losses": 14,
    "win_rate": 63.16,
    "total_pnl": 125.50,
    "total_fees": 8.75,
    "net_pnl": 116.75
  }
}
```

**TTL:** 60 seconds

---

## Data Flow Summary

```
Direction Service                Liquidation Service              Watchlist Service
      │                                │                                │
      ▼                                ▼                                ▼
┌─────────────┐              ┌─────────────────┐              ┌─────────────────┐
│ direction:  │─────────────▶│ liquidation:    │─────────────▶│ watchlist:      │
│ {SYMBOL}    │   reads      │ {SYMBOL}        │   reads      │ {SYMBOL}        │
└─────────────┘              └─────────────────┘              └─────────────────┘
                                                                       │
                                                                       ▼
                                                              ┌─────────────────┐
                                                              │ Execution       │
                                                              │ Service         │
                                                              └────────┬────────┘
                                                                       │
                              ┌────────────────────────────────────────┼────────────────┐
                              │                                        │                │
                              ▼                                        ▼                ▼
                    ┌─────────────────┐                    ┌─────────────────┐  ┌──────────────┐
                    │ trade:          │                    │ watcher_        │  │ Exchange     │
                    │ {PAIR}          │                    │ cooldown:       │  │ API          │
                    └────────┬────────┘                    │ {SYMBOL}        │  │ (Orders)     │
                             │                             └─────────────────┘  └──────────────┘
                             │ reads
                             ▼
                    ┌─────────────────┐
                    │ Order Manager   │
                    │ Service         │
                    └────────┬────────┘
                             │
                             ▼
                    ┌─────────────────┐
                    │ partial_profit: │
                    │ {POSITION_ID}   │
                    └─────────────────┘
```

---

## Useful Redis Commands

```bash
# List all keys for a service
redis-cli KEYS "quant_go:coindcx:direction:*"
redis-cli KEYS "quant_go:coindcx:liquidation:*"
redis-cli KEYS "quant_go:coindcx:watchlist:*"
redis-cli KEYS "quant_go:coindcx:trade:*"

# Get data for a specific symbol
redis-cli GET "quant_go:coindcx:direction:BTCUSDT" | jq .
redis-cli GET "quant_go:coindcx:liquidation:ETHUSDT" | jq .

# Check TTL
redis-cli TTL "quant_go:coindcx:direction:BTCUSDT"

# Count keys per service
redis-cli KEYS "quant_go:coindcx:direction:*" | wc -l
redis-cli KEYS "quant_go:coindcx:watchlist:*" | wc -l

# Delete all keys for a service (use with caution)
redis-cli KEYS "quant_go:coindcx:watchlist:*" | xargs redis-cli DEL
```
