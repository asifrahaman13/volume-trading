# Cumulative Volume Delta (CVD)

Cumulative Volume Delta is a powerful orderflow indicator that tracks the net aggressive buying vs selling pressure over time. It reveals WHO is in control of the market by measuring market orders hitting limit orders.

## Data Source

CVD is calculated from **real aggTrades** data from Binance Futures API. Each aggregated trade contains:

| Field | Description |
|-------|-------------|
| `price` | Execution price |
| `quantity` | Trade size |
| `isBuyerMaker` | If `true`, buyer was passive (limit order), seller was aggressive (market order) |

## Algorithm

### Step 1: Classify Each Trade

```
For each trade:
    if isBuyerMaker == false:
        → Aggressive BUYER (market buy hitting ask)
        → Add to buyVolume
    else:
        → Aggressive SELLER (market sell hitting bid)
        → Add to sellVolume
```

### Step 2: Calculate Per-Candle Delta

```
delta = buyVolume - sellVolume
```

- **Positive delta**: More aggressive buying than selling
- **Negative delta**: More aggressive selling than buying

### Step 3: Cumulative Calculation

```
CVD starts at 0 (from the last impulsive move)

For each candle (chronologically):
    CVD = CVD + candle.delta
```

## Starting Point

CVD resets to **zero at the end of the last impulsive move** (Order Block formation). This provides context-aware analysis:

- For a **bullish OB**: CVD tracks buying pressure during the retracement
- For a **bearish OB**: CVD tracks selling pressure during the retracement

## Interpretation

### CVD Trend Analysis

| CVD Behavior | Market Implication |
|--------------|-------------------|
| Rising CVD | Net aggressive buying - buyers hitting the ask |
| Falling CVD | Net aggressive selling - sellers hitting the bid |
| Flat CVD | Balanced aggression - no clear winner |

### Divergence Signals

| Price Action | CVD Action | Signal |
|--------------|------------|--------|
| Price rising | CVD falling | Bearish divergence - weak rally |
| Price falling | CVD rising | Bullish divergence - weak selloff |
| Price rising | CVD rising | Confirmed strength |
| Price falling | CVD falling | Confirmed weakness |

## Trading Application

### For Bullish Order Block (price dropped, retracing up)

| CVD Pattern | Interpretation | Action |
|-------------|----------------|--------|
| CVD turning positive | Buyers stepping in | ✅ Confirms bullish setup |
| CVD staying negative | Sellers still dominant | ❌ Weak retracement |
| CVD sharply positive | Strong buyer aggression | ✅ High conviction entry |

### For Bearish Order Block (price pumped, retracing down)

| CVD Pattern | Interpretation | Action |
|-------------|----------------|--------|
| CVD turning negative | Sellers stepping in | ✅ Confirms bearish setup |
| CVD staying positive | Buyers still dominant | ❌ Weak retracement |
| CVD sharply negative | Strong seller aggression | ✅ High conviction entry |

## Example Scenario

**Setup**: Bullish OB formed at $100, price dropped to $95, now retracing

1. **Impulsive move ends** → CVD resets to 0
2. **Price retraces to $98** → CVD at +50,000
   - Interpretation: Buyers are aggressively accumulating
3. **Price touches OB zone at $100** → CVD at +120,000
   - Interpretation: Strong buyer conviction, good long entry

**Red Flag**: If price retraces to $100 but CVD is -30,000, sellers are still aggressive despite the bounce - avoid the trade.

## API Endpoint

```
GET /api/chart/cvd?symbol=BTCUSDT&timeframe=15m
```

### Response

```json
[
  {"time": 1775200500, "delta": 12500, "cvd": 12500},
  {"time": 1775201400, "delta": -3200, "cvd": 9300},
  {"time": 1775202300, "delta": 8700, "cvd": 18000}
]
```

### Response Headers

| Header | Description |
|--------|-------------|
| `X-CVD-Start` | Timestamp when CVD calculation started (impulsive move end) |
| `X-CVD-Candles` | Number of candles in the response |

## Frontend Display

CVD is displayed as an **amber line chart** overlaid on the volume histogram at the bottom of the chart. Toggle it using the "CVD" button in the toolbar.

**Timeframe**: The frontend CVD uses the **same timeframe as the candlestick chart**. If you're viewing 30m candles, CVD is calculated on 30m data. Switch to 5m candles and CVD recalculates on 5m data.

The crosshair shows the CVD value with color coding:
- **Green**: Positive CVD (net buying)
- **Red**: Negative CVD (net selling)

## CVD Confirmation for Trade Entry

The execution service uses CVD slope confirmation before placing trades. This is separate from the frontend visualization.

### Algorithm

```
slope = (CVD[current] - CVD[current - lookback]) / lookback

BUY valid if: slope > 0 (CVD increasing)
SELL valid if: slope < 0 (CVD decreasing)
```

### Configuration

| Setting | Description | Default |
|---------|-------------|---------|
| `cvd_confirmation_enabled` | Enable/disable CVD check | `true` |
| `cvd_lookback_candles` | Candles for slope calculation | `5` |
| `cvd_timeframe` | Timeframe for CVD data | Profile-dependent |

### Timeframes by Profile

CVD confirmation uses a **lower timeframe** than the structure detection to catch momentum shifts quickly:

| Profile | Structure TF | CVD Confirmation TF |
|---------|-------------|---------------------|
| Scalping | 5m | 1m |
| Intraday | 30m | 5m |
| Swing | 4h | 15m |

### Trade Flow

1. Orderflow signal detected
2. **CVD confirmation check**:
   - Fetch CVD data at configured timeframe
   - Calculate slope over last 5 candles
   - For BUY: require slope > 0 (momentum building up)
   - For SELL: require slope < 0 (momentum building down)
3. If CVD confirms → Execute trade
4. If CVD doesn't confirm → Skip trade with warning log

## Key Insight

> **CVD shows WHO is aggressive** - market orders hitting limit orders. It reveals the intent behind price movement, not just the movement itself.

A price move without corresponding CVD confirmation is suspect. True institutional accumulation/distribution shows up in CVD before it shows up in price.
