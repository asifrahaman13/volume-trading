# Trading Profiles

The trading system supports three distinct trading profiles, each optimized for different trading styles and timeframes. Profiles are selected via the `TRADING_PROFILE` environment variable.

## Quick Start

```bash
# Set profile via environment variable
export TRADING_PROFILE=scalping   # For quick trades (1m-5m)
export TRADING_PROFILE=intraday   # For day trades (5m-30m)
export TRADING_PROFILE=swing      # For multi-day trades (15m-4h) [DEFAULT]

# Or in .env file
TRADING_PROFILE=swing
```

## Profile Overview

| Profile | HTF Direction | LTF Entry | Hold Time | Best For |
|---------|--------------|-----------|-----------|----------|
| **Scalping** | 5m | 1m | Minutes | Quick profits, tight stops |
| **Intraday** | 30m | 5m | Hours | Day trading, moderate moves |
| **Swing** | 4h | 15m | Days | Larger moves, wider stops |

---

## Scalping Profile

**Use Case**: Quick trades with tight stops, capturing small price movements.

### Timeframes
- **Direction Analysis (HTF)**: 5m
- **Pattern Detection (LTF)**: 1m
- **Execution**: 1m

### Key Characteristics
- Fastest analysis cycle (every 30 seconds)
- Tightest age limits for patterns
- Shortest TTL for watchlist entries
- Best for high-frequency trading

### Configuration Summary

```yaml
# Direction Service
analysis_timeframe: "5m"
direction_ttl: 3600              # 1 hour
analysis_interval_seconds: 60    # Every minute

# Watchlist Service  
choch_timeframe: "1m"
choch_max_age_candles: 30        # 30 minutes
fvg_max_age_candles: 30          # 30 minutes
watchlist_ttl_seconds: 1800      # 30 minutes
execution_interval_seconds: 30   # Every 30 seconds

# Execution Service
ltf_timeframe: "1m"
```

### When to Use
- High volatility markets
- Quick scalp opportunities
- When you can actively monitor trades
- Markets with tight spreads

---

## Intraday Profile

**Use Case**: Day trades held for several hours, capturing intraday swings.

### Timeframes
- **Direction Analysis (HTF)**: 30m
- **Pattern Detection (LTF)**: 5m
- **Execution**: 5m

### Key Characteristics
- Balanced analysis cycle (every 2 minutes)
- Moderate age limits for patterns
- Medium TTL for watchlist entries
- Good balance of frequency and quality

### Configuration Summary

```yaml
# Direction Service
analysis_timeframe: "30m"
direction_ttl: 14400             # 4 hours
analysis_interval_seconds: 300   # Every 5 minutes

# Watchlist Service
choch_timeframe: "5m"
choch_max_age_candles: 48        # 4 hours
fvg_max_age_candles: 48          # 4 hours
watchlist_ttl_seconds: 14400     # 4 hours
execution_interval_seconds: 120  # Every 2 minutes

# Execution Service
ltf_timeframe: "5m"
```

### When to Use
- Standard day trading
- Moderate volatility markets
- When you check trades periodically
- Balanced risk/reward setups

---

## Swing Profile (Default)

**Use Case**: Multi-day trades capturing larger market moves.

### Timeframes
- **Direction Analysis (HTF)**: 4h
- **Pattern Detection (LTF)**: 15m
- **Execution**: 15m

### Key Characteristics
- Slower analysis cycle (every 5 minutes)
- Wider age limits for patterns
- Longest TTL for watchlist entries
- Best for capturing significant moves

### Configuration Summary

```yaml
# Direction Service
analysis_timeframe: "4h"
direction_ttl: 28800             # 8 hours
analysis_interval_seconds: 600   # Every 10 minutes

# Watchlist Service
choch_timeframe: "15m"
choch_max_age_candles: 64        # 16 hours
fvg_max_age_candles: 64          # 16 hours
watchlist_ttl_seconds: 57600     # 16 hours
execution_interval_seconds: 300  # Every 5 minutes

# Execution Service
ltf_timeframe: "15m"
```

### When to Use
- Position trading
- Lower volatility or trending markets
- When you can't monitor frequently
- Larger profit targets

---

## Profile Comparison

### Analysis Intervals

| Service | Scalping | Intraday | Swing |
|---------|----------|----------|-------|
| Direction | 60s | 300s | 600s |
| Watchlist | 30s | 120s | 300s |
| Execution | 30s | 120s | 300s |

### Pattern Age Limits (in candles)

| Pattern | Scalping (1m) | Intraday (5m) | Swing (15m) |
|---------|---------------|---------------|-------------|
| CHOCH Max Age | 30 (30min) | 48 (4h) | 64 (16h) |
| FVG Max Age | 30 (30min) | 48 (4h) | 64 (16h) |
| OB Max Age | 30 (30min) | 48 (4h) | 64 (16h) |

### TTL Settings

| Data | Scalping | Intraday | Swing |
|------|----------|----------|-------|
| Direction | 1h | 4h | 8h |
| Watchlist | 30min | 4h | 16h |
| Liquidation | 1h | 4h | 8h |

---

## Switching Profiles

### Method 1: Environment Variable

```bash
# Linux/Mac
export TRADING_PROFILE=intraday
make direction
make watchlist
make execution

# Windows
set TRADING_PROFILE=intraday
```

### Method 2: .env File

```bash
# .env
TRADING_PROFILE=scalping
```

### Method 3: Docker Compose

```yaml
# compose.yml
services:
  direction:
    environment:
      - TRADING_PROFILE=swing
```

---

## Configuration Files

Each profile has its own configuration directory:

```
configs/
├── scalping/
│   ├── service_direction.yaml
│   ├── service_liquidation.yaml
│   ├── service_watchlist.yaml
│   ├── service_execution.yaml
│   └── service_order_manager.yaml
├── intraday/
│   ├── service_direction.yaml
│   ├── service_liquidation.yaml
│   ├── service_watchlist.yaml
│   ├── service_execution.yaml
│   └── service_order_manager.yaml
└── swing/
    ├── service_direction.yaml
    ├── service_liquidation.yaml
    ├── service_watchlist.yaml
    ├── service_execution.yaml
    └── service_order_manager.yaml
```

### Shared Configuration

All profiles share common settings from:
- `configs/{profile}/shared.yaml` - Common settings (symbols, risk management)

---

## Best Practices

### Choosing a Profile

1. **Scalping**: Use when market is volatile and you can monitor actively
2. **Intraday**: Use for standard day trading with periodic monitoring
3. **Swing**: Use for position trading or when you can't monitor frequently

### Profile Consistency

Always run all services with the same profile:

```bash
# Correct - all services use same profile
TRADING_PROFILE=intraday make direction
TRADING_PROFILE=intraday make watchlist
TRADING_PROFILE=intraday make execution

# Wrong - mixed profiles will cause issues
TRADING_PROFILE=scalping make direction
TRADING_PROFILE=swing make execution  # Mismatch!
```

### Customizing Profiles

To customize a profile, edit the YAML files in the corresponding directory:

```bash
# Edit scalping direction settings
vim configs/scalping/service_direction.yaml

# Edit swing watchlist settings
vim configs/swing/service_watchlist.yaml
```

---

## API Endpoint

The active profile is exposed via the web UI:

```bash
# Get current profile
curl http://localhost:3000/api/profile

# Response
{
  "profile": "swing",
  "direction_timeframe": "4h",
  "watchlist_timeframe": "15m",
  "execution_timeframe": "15m"
}
```

---

## Related Documentation

- [Configuration Reference](./configuration.md)
- [Architecture Overview](./architecture.md)
- [Direction Service](../services/direction.md)
- [Watchlist Service](../services/watchlist.md)
- [Execution Service](../services/execution.md)
