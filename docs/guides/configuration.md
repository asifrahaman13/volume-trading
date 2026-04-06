# Configuration Reference

## Environment Variables

The following settings are configured via `.env` file:

```bash
# .env

# =========================
# Exchange API Credentials
# =========================
COINDCX_API_KEY=your_api_key_here
COINDCX_API_SECRET=your_api_secret_here

# =========================
# Redis Connection
# =========================
REDIS_HOST=localhost
REDIS_PORT=6379
REDIS_USERNAME=default
REDIS_PASSWORD=your_redis_password

# =========================
# Trading Profile
# =========================
TRADING_PROFILE=swing  # scalping, intraday, swing

# =========================
# Trade Amounts
# =========================
TRADE_AMOUNT_USDT=90
TRADE_AMOUNT_PERCENT=98

# =========================
# Position Limits
# =========================
MAX_OPEN_POSITIONS=1
```

### Environment Variable Priority

Environment variables **override** YAML config values:

| Env Variable | Overrides | Description |
|--------------|-----------|-------------|
| `TRADING_PROFILE` | Config folder selection | scalping, intraday, swing |
| `TRADE_AMOUNT_USDT` | `strategy.watcher.trade_amount_usdt` | Fixed trade amount |
| `TRADE_AMOUNT_PERCENT` | `strategy.watcher.trade_amount_percent` | % of balance |
| `MAX_OPEN_POSITIONS` | `position_limits.max_open_positions` | Max concurrent positions |
| `REDIS_HOST` | `redis.host` | Redis server host |
| `REDIS_PORT` | `redis.port` | Redis server port |

---

## Trading Profiles

The system supports three trading profiles. See [Trading Profiles](./trading-profiles.md) for detailed documentation.

```bash
# Set profile via environment variable
export TRADING_PROFILE=scalping   # Quick trades (1m-5m)
export TRADING_PROFILE=intraday   # Day trades (5m-30m)  
export TRADING_PROFILE=swing      # Swing trades (15m-4h) [DEFAULT]
```

---

## Complete CHOCH Configuration

```yaml
# configs/service_execution.yaml
strategy:
  strategy_execution:
    # CHOCH Detection
    choch_enabled: true                          # Enable CHOCH algorithm
    # NOTE: choch_candles is now calculated DYNAMICALLY based on zone creation timestamp
    choch_analysis_candles: 480                  # Candles to analyze
    choch_max_age_candles: 150                   # Max age of first break (150x5m = 12.5hrs)
    choch_swing_lookback: 5                      # Swing validation lookback (both sides)
    choch_timeframe: "5m"                        # CHOCH analysis timeframe
    
    # CHOCH Behavior
    choch_entry_level_pct: 0.50                  # Entry level (50% between swing and break)
    choch_require_liquidation_zone_touch: true   # Require break in liquidity zone
    
    # CHOCH Break Confirmation
    choch_confirmation_enabled: true             # Enable swing-based confirmation after break
    
    # Order Block Entry (Alternative to FVG)
    order_block_enabled: false                   # Enable Order Block pattern detection
    order_block_require_liquidation_zone_touch: false  # OB must be in liquidation zone
    order_block_entry_level_pct: 0.50            # 50% mitigation (entry within OB body)
    order_block_min_impulsive: 2                 # Minimum impulsive candles in the move
    order_block_max_lookback: 30                 # Maximum candles to look back for OB
    order_block_displacement_mult: 1.5           # Displacement must be >= this * OB body
    order_block_max_opposite_in_move: 1          # Max opposite candles allowed within impulsive move
    
    # Risk Management
    sl_type: "behind_candle"                     # Use pattern-specific SL
    sl_buffer_percent: 0.002                     # 0.2% SL buffer

# configs/shared.yaml  
risk_management:
  min_risk_reward_ratio: 3.0                     # Minimum R:R required (TP must be >= 3x SL distance)
  max_sl_distance_pct: 7.0                       # Maximum SL distance (skip trades beyond this)
  min_sl_distance_pct: 0.2                       # Minimum SL distance (skip noise trades)
  max_tp_distance_pct: 20.0                      # Maximum TP distance (skip if no target within this)
```

---

## Key Configuration Rules

```yaml
# CRITICAL: choch_candles is now DYNAMIC
# Calculated based on zone creation timestamp - no hardcoding needed
# The system fetches candles from zone creation time to now + buffer

# Age validation prevents stale trades
choch_max_age_candles: 150      # Max 150 candles ago for valid break (12.5 hours on 5M)
# Too high (300+): Allows stale entries, poor timing
# Too low (10-20): Rejects too many valid opportunities  

# Swing validation ensures quality
choch_swing_lookback: 5         # 5-candle swing validation (both sides)

# Order Block impulsive move tolerance
order_block_max_opposite_in_move: 1  # Allow 1 opposite candle within impulsive sequence
# Set to 0 for strictly consecutive impulsive candles
# Set to 2+ for more lenient detection in choppy markets
```

---

## Direction Service Configuration

The direction service uses market structure analysis to determine market direction.

```yaml
# configs/{profile}/service_direction.yaml
redis:
  # Timeframe for direction analysis
  analysis_timeframe: "4h"           # HTF timeframe (4h for swing, 30m for intraday, 5m for scalping)
  direction_ttl: 28800               # Cache TTL in seconds
  analysis_interval_seconds: 600     # How often to run analysis
  max_candles: 186                   # Maximum candles to fetch
  swing_point_lookback: 5            # Lookback for swing point detection
  max_workers: 400                   # Concurrent workers

  # Swing point requirements
  min_swings_required: 2             # Minimum swings for analysis
  subsequence_threshold_pct: 50.0    # % of swings needed for direction
  tiebreaker_delta_threshold_pct: 1.5 # Delta threshold for tiebreaker

  # Manipulation filtering
  manipulation_filter_enabled: true
  manipulation_wick_threshold: 0.65  # 65% wick ratio
  manipulation_atr_multiplier: 3.0   # 3x ATR for wick size
```

---

## Liquidation Service Configuration

```yaml
# configs/service_liquidation.yaml
order_block_zones_enabled: true
order_block_min_candles: 3           # Minimum candles for valid OB
order_block_max_age_candles: 50      # Maximum age of OB in candles
order_block_min_strength: 0.3        # Minimum strength score
order_block_min_impulsive: 2         # Minimum impulsive candles in the move
order_block_max_lookback: 30         # Maximum candles to look back for OB
order_block_displacement_mult: 2.0   # Displacement must be >= this * OB body size
order_block_max_opposite_in_move: 1  # Max opposite candles allowed within impulsive move

fvg_zones_enabled: true
fvg_min_gap_atr_pct: 0.30            # Minimum gap size as % of ATR (30%)
```

---

## Execution Service Configuration (CHOCH-Based Entry)

The execution service uses **CHOCH-based entry**:

```yaml
# configs/{profile}/service_execution.yaml
strategy:
  watcher:
    enabled: true
    execution_enabled: true  # Set to false for dry run
    
    # LTF settings for CHOCH detection
    ltf_timeframe: "5m"
    ltf_candles: 100
    
    # CHOCH detection settings
    choch_swing_lookback: 3      # Swing lookback for BOS validation
    choch_max_age_candles: 50    # Max age of CHOCH to be valid
    
    # Order execution
    order_type: "market"
    leverage: 10
    
    # SL/TP
    sl_buffer_percent: 0.1
    use_watchlist_tp: true
    default_tp_risk_reward_multiple: 3.0
    
    # Trade cooldown
    trade_cooldown_enabled: true
    trade_cooldown_minutes: 5
```

### Execution Service Parameters

| Parameter | Default | Description |
|-----------|---------|-------------|
| `ltf_timeframe` | `5m` | LTF timeframe for CHOCH detection |
| `ltf_candles` | `100` | Number of candles to fetch |
| `choch_swing_lookback` | `3` | Swing lookback for BOS validation |
| `choch_max_age_candles` | `50` | Max age of CHOCH break |
| `order_type` | `market` | Order type (market/limit) |
| `sl_buffer_percent` | `0.1` | SL buffer percentage |
| `use_watchlist_tp` | `true` | Use HTF liquidation zone as TP |
| `default_tp_risk_reward_multiple` | `3.0` | Default R:R when no HTF target |

---

## Entry, SL, TP Configuration

```yaml
# configs/service_execution.yaml
strategy:
  strategy_execution:
    # Entry Settings
    fvg_entry_level_pct: 0.60           # 60% into FVG gap
    orderblock_entry_level_pct: 0.50    # 50% into Order Block body
    
    # Stop Loss Settings
    sl_type: "behind_candle"            # Use pattern-specific SL
    sl_buffer_percent: 0.002            # 0.2% buffer beyond swing
    
    # Swing Detection for SL
    choch_swing_lookback: 5             # Candles on each side for swing detection

risk_management:
    # SL Distance Limits
    max_sl_distance_pct: 7.0            # Skip trades with SL > 7%
    min_sl_distance_pct: 0.2            # Skip noise trades with SL < 0.2%
    
    # TP Settings
    min_risk_reward_ratio: 3.0          # Minimum R:R required
    max_tp_distance_pct: 20.0           # Maximum TP distance
    allow_no_liquidity_target: true     # Allow default R:R based TP
    default_tp_risk_reward_multiple: 3.0  # Default R:R when no HTF target
```

---

## Parameter Quick Reference

### Direction Service Parameters

| Parameter | Default | Description |
|-----------|---------|-------------|
| `analysis_timeframe` | `4h` | HTF timeframe for direction analysis |
| `direction_ttl` | `28800` | Cache TTL in seconds |
| `analysis_interval_seconds` | `600` | Analysis interval |
| `max_candles` | `186` | Maximum candles to fetch |
| `swing_point_lookback` | `5` | Lookback for swing detection |
| `min_swings_required` | `2` | Minimum swing points needed |
| `manipulation_filter_enabled` | `true` | Enable manipulation wick filtering |
| `manipulation_wick_threshold` | `0.65` | Wick ratio threshold (65%) |
| `manipulation_atr_multiplier` | `3.0` | ATR multiplier for wick size |

### Watchlist Service Parameters

| Parameter | Default | Description |
|-----------|---------|-------------|
| `choch_timeframe` | `5m` | LTF timeframe for CHOCH detection |
| `choch_max_age_candles` | `5` | Max age of CHOCH break |
| `choch_swing_lookback` | `5` | Swing validation lookback |
| `fvg_enabled` | `true` | Enable FVG detection |
| `fvg_entry_level_pct` | `0.60` | FVG entry level (60%) |
| `order_block_enabled` | `true` | Enable Order Block detection |
| `order_block_entry_level_pct` | `0.50` | OB entry level (50%) |
| `watchlist_ttl_seconds` | `57600` | Watchlist entry TTL |

### Execution Service Parameters

| Parameter | Default | Description |
|-----------|---------|-------------|
| `ltf_timeframe` | `5m` | LTF timeframe for CHOCH detection |
| `ltf_candles` | `100` | Number of candles to fetch |
| `choch_swing_lookback` | `3` | Swing lookback for BOS validation |
| `choch_max_age_candles` | `50` | Max age of CHOCH break |
| `order_type` | `market` | Order type (market/limit) |
| `sl_buffer_percent` | `0.1` | SL buffer percentage |

> **Note**: Parameters vary by trading profile. See [Trading Profiles](./trading-profiles.md).

### Risk Management Parameters

| Parameter | Default | Description |
|-----------|---------|-------------|
| `min_risk_reward_ratio` | `3.0` | Minimum R:R required |
| `max_sl_distance_pct` | `7.0` | Maximum SL distance |
| `min_sl_distance_pct` | `0.2` | Minimum SL distance |
| `max_tp_distance_pct` | `20.0` | Maximum TP distance |
| `default_tp_risk_reward_multiple` | `3.0` | Default R:R when no target |

---

## Related Documentation

- [Trading Profiles](./trading-profiles.md)
- [CHOCH Algorithm](../algorithms/choch.md)
- [BOS Algorithm](../algorithms/bos.md)
- [Direction Service](../services/direction.md)
- [Execution Service](../services/execution.md)
- [Risk Management](../trading/risk-management.md)
