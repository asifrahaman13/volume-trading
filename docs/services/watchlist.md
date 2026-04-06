# Watchlist Service

The Watchlist Service monitors symbols at key Volume Profile levels and publishes them for orderflow analysis.

## Overview

The Watchlist Service acts as the symbol selection layer:

1. **Reads** Volume Profile data from Redis
2. **Checks** if current price is at key VP levels (POC, VAH, VAL, HVN, LVN)
3. **Publishes** qualifying symbols to Redis for the Orderflow Service

## Architecture

```
Volume Profile Data (Redis)
         │
         ▼
┌─────────────────┐
│ Watchlist       │
│ Service         │
│                 │
│ - Read VP data  │
│ - Check levels  │
│ - Publish       │
└─────────────────┘
         │
         ▼
orderflow:symbols (Redis)
         │
         ▼
Orderflow Service
```

## Volume Profile Level Detection

The service checks if the current price is within 0.15% of key VP levels:

```go
threshold := currentPrice * 0.0015  // 0.15%

// Check each level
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

### Level Types

| Level | Description | Trading Context |
|-------|-------------|-----------------|
| **POC** | Point of Control | Strong S/R, mean reversion |
| **VAH** | Value Area High | Resistance zone |
| **VAL** | Value Area Low | Support zone |
| **HVN_TOP** | Top of High Volume Node | Resistance |
| **HVN_BOT** | Bottom of High Volume Node | Support |
| **LVN_TOP** | Top of Low Volume Node | Breakout level |
| **LVN_BOT** | Bottom of Low Volume Node | Breakout level |

## Configuration

```yaml
# configs/scalping/service_watchlist.yaml

redis:
  execution_interval_seconds: 30  # How often to check for symbols

strategy:
  strategy_execution:
    enabled: true
    choch_timeframe: "1m"         # Candle timeframe
    execution_timeframe: "1m"
```

## Redis Output

### Published to `orderflow:symbols`

```json
{
  "BTCUSDT": "POC",
  "ETHUSDT": "VAL",
  "SOLUSDT": "VAH"
}
```

The Orderflow Service reads this and subscribes to WebSocket streams for these symbols.

## Logging

```
INFO  Found 15 symbols at key VP levels
INFO  ├ at_POC: 3
INFO  ├ at_VAH: 4
INFO  ├ at_VAL: 5
INFO  ├ at_HVN: 2
INFO  └ at_LVN: 1
INFO  Published symbols to orderflow:symbols
```

## Running

```bash
make watchlist
# or
go run ./cmd/service_watchlist --config ./configs/service_watchlist.yaml
```
