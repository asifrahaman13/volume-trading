# Telegram Notifications

The trading system supports real-time trade notifications via Telegram using the MTProto protocol (same as Telethon in Python). When a trade is executed, you receive a detailed notification with trade information and chart screenshots.

## Features

- **Real-time notifications** when trades are executed
- **Formatted messages** with trade details (entry, SL, TP, position size, risk metrics)
- **Chart screenshots** captured from the frontend UI:
  - HTF chart with liquidation zones
  - Watchlist chart with POI zones
  - LTF chart with BOS and entry levels
- **Persistent authentication** - authenticate once, session is saved

## Setup

### 1. Get Telegram API Credentials

1. Go to [my.telegram.org](https://my.telegram.org)
2. Log in with your phone number
3. Click on "API development tools"
4. Create a new application (if you haven't already)
5. Note down your **API ID** and **API Hash**

### 2. Create a Telegram Channel

1. Open Telegram and create a new channel (or use an existing one)
2. Get the channel ID:
   - Open the channel in [Telegram Web](https://web.telegram.org)
   - The URL will be like `https://web.telegram.org/k/#-1234567890`
   - The number after `#` is your channel ID (keep the `-` prefix)
   - For channels, prepend `-100` to the ID: `-100` + `1234567890` = `-1001234567890`

### 3. Configure Environment Variables

Add these to your `.env` file:

```bash
# Required
TELEGRAM_API_ID=12345678
TELEGRAM_API_HASH=your_api_hash_here
TELEGRAM_PHONE=+1234567890
TELEGRAM_CHAT_ID=-1001234567890

# Optional (with defaults)
TELEGRAM_SESSION_FILE=secret/telegram_session.json
TELEGRAM_CHART_BASE_URL=http://localhost:3000

# Chart candle counts (optional)
TELEGRAM_HTF_CHART_CANDLES=200       # HTF/Liquidation chart
TELEGRAM_WATCHLIST_CHART_CANDLES=200 # Watchlist/POI chart
TELEGRAM_LTF_CHART_CANDLES=100       # LTF/Execution chart
```

### 4. First-Time Authentication

Run the test command to authenticate:

```bash
TRADING_PROFILE=swing make telegram-test
```

You'll be prompted to enter the OTP code sent to your phone. After successful authentication, the session is saved to `secret/telegram_session.json` and will be reused for future runs.

## Notification Format

When a trade is executed, you'll receive a message like this:

```
🟢 LONG TRADE EXECUTED
━━━━━━━━━━━━━━━━━━━━━━━━━━━

CRVUSDT on CoinDCX
⏰ 26 Mar 2026, 10:38:23 UTC

📍 Entry Details
├ Entry: 0.4523
├ Stop Loss: 0.4412 (2.45%)
└ Take Profit: 0.4856 (7.36%)

💰 Position
├ Size: 221.5000
├ Value: $100.18
└ Leverage: 1x

📈 Risk Metrics
├ R:R Ratio: 1:3.00
├ Risk: $2.46
└ Target: $7.38

🔍 Context
├ Structure: bullish
├ Pattern: CHOCH
├ Algorithm: structure_break
└ Timeframes: 4h → 5m → 1m

🎯 Target: 0.4950 (swing_high)
```

Plus three chart images showing:
1. **HTF Chart** - 4h timeframe with liquidation zones
2. **Watchlist Chart** - 5m timeframe with POI zones, FVGs, Order Blocks
3. **LTF Chart** - 1m timeframe with BOS levels and entry point

## Configuration Options

| Variable | Description | Default |
|----------|-------------|---------|
| `TELEGRAM_API_ID` | Your Telegram API ID | Required |
| `TELEGRAM_API_HASH` | Your Telegram API Hash | Required |
| `TELEGRAM_PHONE` | Phone number with country code | Required |
| `TELEGRAM_CHAT_ID` | Channel/Chat ID to send messages | Required |
| `TELEGRAM_SESSION_FILE` | Path to session file | `secret/telegram_session.json` |
| `TELEGRAM_CHART_BASE_URL` | Base URL for chart screenshots | `http://localhost:3000` |
| `TELEGRAM_HTF_CHART_CANDLES` | Candles for HTF chart | `200` |
| `TELEGRAM_WATCHLIST_CHART_CANDLES` | Candles for watchlist chart | `200` |
| `TELEGRAM_LTF_CHART_CANDLES` | Candles for LTF chart | `100` |

## Testing

Test the Telegram integration without placing actual trades:

```bash
# Test with default symbol (BTCUSDT)
TRADING_PROFILE=swing make telegram-test

# Test with specific symbol
TRADING_PROFILE=swing SYMBOL=ETHUSDT make telegram-test
```

This will:
1. Connect to Telegram (authenticate if needed)
2. Send a sample trade notification
3. Capture and send chart screenshots

## Architecture

The notification system consists of:

- **`internal/config/config.go`** - Telegram configuration loading from environment
- **`internal/repository/telegram.go`** - MTProto client wrapper using `gotd/td`
- **`internal/services/notifications/service.go`** - Notification orchestration
- **`internal/screenshots/capturer.go`** - Headless Chrome screenshot capture
- **`cmd/cli/telegram-test/main.go`** - Test CLI command

### Flow

1. Trade is executed in the execution service
2. `sendTradeNotification()` is called (non-blocking, runs in goroutine)
3. Trade details are formatted into an HTML message
4. Message is sent via MTProto
5. Chart screenshots are captured using headless Chrome
6. Screenshots are uploaded as a media group

## Troubleshooting

### CHANNEL_INVALID Error

This error occurs when the channel cannot be found. Solutions:
- Make sure you've opened/joined the channel in your Telegram app
- Verify the channel ID format (should be `-100` + channel ID)
- Delete the session file and re-authenticate

### Session Expired

If authentication fails after working previously:
```bash
rm secret/telegram_session.json
TRADING_PROFILE=swing make telegram-test
```

### Charts Not Capturing

Ensure the web server is running:
```bash
make server
```

The chart capture requires the frontend to be accessible at the configured `TELEGRAM_CHART_BASE_URL`.

## Security Notes

- The session file (`telegram_session.json`) contains your authenticated session - keep it secure
- The `secret/` folder is in `.gitignore` by default
- Never commit API credentials or session files to version control
