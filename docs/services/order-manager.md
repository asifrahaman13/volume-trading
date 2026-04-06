# Order Manager Service

The Order Manager Service handles position management, including trailing stop-loss updates, stale order cancellation, and partial profit taking.

## Overview

The Order Manager runs independently to manage open positions:

1. **Cancels** stale open orders that haven't filled
2. **Updates** trailing stop-loss based on swing points
3. **Executes** partial profit taking at predefined R:R levels
4. **Closes** positions when max TP payout is reached

## Configuration

Located at `configs/service_order_manager.yaml`:

```yaml
order_manager:
  enabled: true
  interval_minutes: 5        # Check every 5 minutes
  cancel_after_minutes: 360  # Cancel orders older than 6 hours
  max_workers: 400           # Parallel processing workers
```

## Trailing Stop-Loss

The trailing SL uses **swing point detection** to dynamically adjust stop-loss levels.

### How It Works

1. **Original SL from Redis**: Uses the original SL distance stored when trade was placed (not current SL which may have moved)
2. **Tier Selection**: Selects appropriate tier based on original SL distance percentage
3. **Activation**: Starts trailing when profit reaches `activation_sl_multiple` × SL distance
4. **Swing-Based**: Trails to recent swing highs (short) or swing lows (long)

### SL Tiers

Different behavior based on how tight the original SL was:

| Tier | SL Distance | Activation | Max TP Payout |
|------|-------------|------------|---------------|
| 1    | < 0.5%      | 1.0x       | None          |
| 2    | 0.5% - 1.0% | 0.8x       | None          |
| 3    | 1.0% - 1.5% | 0.7x       | 3.5x          |
| 4    | > 1.5%      | 0.5x       | 3.0x          |

### Configuration

```yaml
trailing_sl:
  enabled: true
  timeframe: "5m"
  candle_lookback: 250
  swing_lookback: 10
  sl_buffer_pct: 0.001    # 0.1% buffer beyond swing point
  only_improve: true      # Only move SL in favorable direction
```

## Partial Profit Taking

Automatically closes portions of profitable positions at different levels.

### How It Works

1. **Conditions**: Each tier requires BOTH min R:R AND min profit % to be met
2. **One-Time**: Each tier can only trigger ONCE per position (tracked in Redis)
3. **Sequential**: Tiers are evaluated in order - lower tiers trigger first
4. **Remaining Position**: Percentage is applied to remaining quantity

### Configuration

```yaml
partial_profit:
  enabled: true
  tiers:
    # Tier 1: Close 40% at 1.5R AND 2% profit
    - min_rr_multiple: 1.5
      min_profit_pct: 2.0
      close_percent: 0.4
    
    # Tier 2: Close 50% of remaining at 2.5R AND 2.5% profit
    - min_rr_multiple: 2.5
      min_profit_pct: 2.5
      close_percent: 0.5
```

### Example

Position: 100 units, Entry: $100, Original SL: $99 (1% risk)

| Event | Price | Profit % | R:R | Action | Closed | Remaining |
|-------|-------|----------|-----|--------|--------|-----------|
| Entry | $100  | 0%       | 0   | -      | 0      | 100       |
| Tier 1| $102  | 2%       | 2.0 | Close 40% | 40  | 60        |
| Tier 2| $102.50| 2.5%    | 2.5 | Close 50% of 60 | 30 | 30   |
| Final | -     | -        | -   | Rides to TP/SL | - | 30     |

**Result**: 70 units closed via partial profit, 30 units ride with trailing SL.

### R:R Calculation

```
R:R = profit_pct / original_sl_distance_pct
```

**Important**: Uses ORIGINAL SL distance from Redis, not current SL (which may have trailed).

## Redis Keys

The service uses these Redis keys:

| Key Pattern | Purpose |
|-------------|---------|
| `{prefix}:trade:{pair}` | Original trade data (entry, SL, TP) |
| `{prefix}:partial_profit:{position_id}` | Partial profit state (tiers executed) |

## Running the Service

```bash
make order-manager
# or
go run ./cmd/service_order_manager --config ./configs/service_order_manager.yaml
```

## Position Lifecycle

```
Entry → Monitor → Partial TP → Trail SL → Max TP Payout → Exit
  │        │          │           │            │            │
  └─ Store └─ Check   └─ Close    └─ Move SL   └─ Close     └─ Final
     in      profit     portion     to swing     full         close
     Redis   levels                 point        position
```

## Logs

Key log messages to watch:

```
💰 Executing partial profit - Tier triggered
✅ Partial profit executed successfully - Closed portion
🔒 Moving SL to break-even - Breakeven activated
💰 Max TP payout reached - Closing full position
```
