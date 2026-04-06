// Command telegram_test tests the Telegram notification integration.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/joho/godotenv"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/screenshots"
)

var (
	configPath = flag.String("config", "", "Path to config file (auto-detected from TRADING_PROFILE if not set)")
	symbol     = flag.String("symbol", "BTCUSDT", "Symbol to test chart capture")
)

func main() {
	flag.Parse()

	// Load .env file
	if err := godotenv.Load(); err != nil {
		fmt.Println("Warning: .env file not found, using environment variables")
	}

	// Load config
	cfg, err := loadConfig()
	if err != nil {
		fmt.Printf("❌ Failed to load config: %v\n", err)
		os.Exit(1)
	}

	// Build Telegram config from environment
	telegramCfg := cfg.Telegram

	// Get timeframes - use config values or defaults
	htfTimeframe := cfg.Redis.AnalysisTimeframe
	watchlistTimeframe := cfg.Strategy.StrategyExecution.CHOCHTimeframe
	ltfTimeframe := cfg.Strategy.Watcher.LTFTimeframe

	if htfTimeframe == "" {
		htfTimeframe = "4h"
	}
	if watchlistTimeframe == "" {
		watchlistTimeframe = "5m"
	}
	if ltfTimeframe == "" {
		ltfTimeframe = "1m"
	}

	fmt.Println("=== Telegram Integration Test ===")
	fmt.Printf("Symbol: %s\n", *symbol)
	fmt.Printf("HTF Timeframe: %s\n", htfTimeframe)
	fmt.Printf("Watchlist Timeframe: %s\n", watchlistTimeframe)
	fmt.Printf("LTF Timeframe: %s\n", ltfTimeframe)
	fmt.Printf("API ID: %d\n", telegramCfg.APIID)
	if len(telegramCfg.APIHash) > 8 {
		fmt.Printf("API Hash: %s...\n", telegramCfg.APIHash[:8])
	}
	fmt.Printf("Phone: %s\n", telegramCfg.Phone)
	fmt.Printf("Chat ID: %d\n", telegramCfg.ChatID)
	fmt.Printf("Session File: %s\n", telegramCfg.SessionFile)
	fmt.Printf("Chart Base URL: %s\n", telegramCfg.ChartBaseURL)
	fmt.Printf("Enabled: %v\n", telegramCfg.Enabled)
	fmt.Println()

	if !telegramCfg.Enabled {
		fmt.Println("❌ Telegram is not enabled. Check your environment variables:")
		fmt.Println("   - TELEGRAM_API_ID")
		fmt.Println("   - TELEGRAM_API_HASH")
		fmt.Println("   - TELEGRAM_PHONE")
		fmt.Println("   - TELEGRAM_CHAT_ID")
		os.Exit(1)
	}

	// Check if session file exists
	if _, err := os.Stat(telegramCfg.SessionFile); err == nil {
		fmt.Printf("✅ Session file found: %s (will reuse authentication)\n", telegramCfg.SessionFile)
	} else {
		fmt.Printf("📝 No session file found, will need to authenticate\n")
	}
	fmt.Println()

	// Run the test
	if err := runTest(telegramCfg, htfTimeframe, watchlistTimeframe, ltfTimeframe); err != nil {
		fmt.Printf("❌ Test failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("\n=== Test completed successfully! ===")
}

func loadConfig() (*config.Config, error) {
	// Determine config path
	cfgPath := *configPath
	if cfgPath == "" {
		// Auto-detect from TRADING_PROFILE
		profile := os.Getenv("TRADING_PROFILE")
		if profile != "" {
			// Load execution service config to get all timeframes
			cfgPath = fmt.Sprintf("./configs/%s/service_execution.yaml", profile)
		} else {
			cfgPath = "./configs/swing/service_execution.yaml"
		}
	}

	fmt.Printf("Loading config from: %s\n", cfgPath)
	return config.Load(cfgPath)
}

func runTest(telegramCfg config.TelegramConfig, htfTimeframe, watchlistTimeframe, ltfTimeframe string) error {
	// Create context with cancellation
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle interrupt
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println("\nInterrupted, shutting down...")
		cancel()
	}()

	// Create session storage (this persists auth across runs)
	sessionStorage := &session.FileStorage{
		Path: telegramCfg.SessionFile,
	}

	// Create client
	client := telegram.NewClient(telegramCfg.APIID, telegramCfg.APIHash, telegram.Options{
		SessionStorage: sessionStorage,
	})

	// Run client - this is the main event loop
	return client.Run(ctx, func(ctx context.Context) error {
		fmt.Println("📡 Connected to Telegram servers")

		// Check auth status
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return fmt.Errorf("failed to get auth status: %w", err)
		}

		if !status.Authorized {
			fmt.Println("🔐 Authentication required...")
			if err := authenticate(ctx, client, telegramCfg.Phone); err != nil {
				return fmt.Errorf("authentication failed: %w", err)
			}
			fmt.Println("✅ Authentication successful! Session saved.")
		} else {
			fmt.Println("✅ Already authenticated (session reused)")
		}

		// Get API client
		api := client.API()

		// Resolve the chat peer
		peer, err := resolvePeer(ctx, api, telegramCfg.ChatID)
		if err != nil {
			return fmt.Errorf("failed to resolve chat: %w", err)
		}
		fmt.Printf("✅ Chat resolved successfully\n")

		// Send test message
		sender := message.NewSender(api)

		// Send a full sample trade notification with HTML formatting
		fmt.Println("📤 Sending sample trade notification...")
		sampleTrade := formatSampleTradeMessage(*symbol, htfTimeframe, watchlistTimeframe, ltfTimeframe)
		_, err = sender.To(peer).StyledText(ctx, html.String(nil, sampleTrade))
		if err != nil {
			return fmt.Errorf("failed to send message: %w", err)
		}
		fmt.Println("✅ Sample trade notification sent!")

		// Test chart screenshots
		fmt.Println("\n--- Testing Chart Screenshots ---")
		fmt.Printf("Note: Web server must be running at %s\n", telegramCfg.ChartBaseURL)
		candles := screenshots.ChartCandleCounts{
			HTF:       telegramCfg.HTFChartCandles,
			Watchlist: telegramCfg.WatchlistChartCandles,
			LTF:       telegramCfg.LTFChartCandles,
		}
		if err := testChartScreenshots(ctx, api, peer, telegramCfg.ChartBaseURL, *symbol, htfTimeframe, watchlistTimeframe, ltfTimeframe, candles); err != nil {
			fmt.Printf("⚠️ Chart test had errors: %v\n", err)
		}

		return nil
	})
}

func authenticate(ctx context.Context, client *telegram.Client, phone string) error {
	codePrompt := func(ctx context.Context, sentCode *tg.AuthSentCode) (string, error) {
		fmt.Printf("\n📱 Enter the code sent to %s: ", phone)
		reader := bufio.NewReader(os.Stdin)
		code, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(code), nil
	}

	flow := auth.NewFlow(
		auth.Constant(phone, "", auth.CodeAuthenticatorFunc(codePrompt)),
		auth.SendCodeOptions{},
	)

	if err := client.Auth().IfNecessary(ctx, flow); err != nil {
		return fmt.Errorf("auth flow failed: %w", err)
	}

	return nil
}

func resolvePeer(ctx context.Context, api *tg.Client, chatID int64) (tg.InputPeerClass, error) {
	if chatID > 0 {
		return &tg.InputPeerUser{UserID: chatID}, nil
	} else if chatID < -1000000000000 {
		// This is a channel/supergroup
		channelID := -chatID - 1000000000000

		// Get dialogs to find the channel with its access hash
		fmt.Printf("🔍 Looking for channel ID: %d in dialogs...\n", channelID)

		dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetPeer: &tg.InputPeerEmpty{},
			Limit:      100,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get dialogs: %w", err)
		}

		// Extract chats from dialogs response
		var chats []tg.ChatClass
		switch d := dialogs.(type) {
		case *tg.MessagesDialogs:
			chats = d.Chats
		case *tg.MessagesDialogsSlice:
			chats = d.Chats
		}

		// Find our channel
		for _, chat := range chats {
			if channel, ok := chat.(*tg.Channel); ok {
				if channel.ID == channelID {
					fmt.Printf("📢 Channel: %s (ID: %d)\n", channel.Title, channel.ID)
					return &tg.InputPeerChannel{
						ChannelID:  channel.ID,
						AccessHash: channel.AccessHash,
					}, nil
				}
			}
		}

		return nil, fmt.Errorf("channel %d not found in dialogs - make sure you've joined/opened the channel in Telegram first", channelID)
	} else {
		return &tg.InputPeerChat{ChatID: -chatID}, nil
	}
}

func testChartScreenshots(ctx context.Context, api *tg.Client, peer tg.InputPeerClass, baseURL, symbol, htfTimeframe, watchlistTimeframe, ltfTimeframe string, candles screenshots.ChartCandleCounts) error {
	fmt.Println("📸 Capturing chart screenshots using headless Chrome...")
	fmt.Printf("   Base URL: %s\n", baseURL)
	fmt.Printf("   Symbol: %s\n", symbol)
	fmt.Printf("   HTF (Liquidation): %s (%d candles)\n", htfTimeframe, candles.HTF)
	fmt.Printf("   Watchlist (POI): %s (%d candles)\n", watchlistTimeframe, candles.Watchlist)
	fmt.Printf("   LTF (Entry): %s (%d candles)\n", ltfTimeframe, candles.LTF)

	// Create screenshot capturer
	capturer := screenshots.NewCapturer(baseURL)
	if err := capturer.Start(ctx); err != nil {
		return fmt.Errorf("failed to start capturer: %w", err)
	}
	defer capturer.Stop()

	fmt.Printf("   Capturing charts for %s...\n", symbol)

	// Capture all three chart types with correct timeframes and candle counts
	htf, watchlist, execution, err := capturer.CaptureTradeCharts(ctx, symbol, htfTimeframe, watchlistTimeframe, ltfTimeframe, candles)
	if err != nil {
		fmt.Printf("   ⚠️ Some captures failed: %v\n", err)
	}

	up := uploader.NewUploader(api)
	sentCount := 0

	// Send HTF chart
	if len(htf) > 0 {
		fmt.Printf("   ✅ HTF chart: %d bytes\n", len(htf))
		file, err := up.FromBytes(ctx, fmt.Sprintf("%s_htf.png", symbol), htf)
		if err == nil {
			_, err = api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
				Peer:     peer,
				Media:    &tg.InputMediaUploadedPhoto{File: file},
				Message:  fmt.Sprintf("📊 %s - %s (Liquidation Zones)", symbol, htfTimeframe),
				RandomID: time.Now().UnixNano(),
			})
			if err == nil {
				sentCount++
			}
		}
	} else {
		fmt.Println("   ❌ HTF chart capture failed")
	}

	// Send Watchlist chart
	if len(watchlist) > 0 {
		fmt.Printf("   ✅ Watchlist chart: %d bytes\n", len(watchlist))
		file, err := up.FromBytes(ctx, fmt.Sprintf("%s_watchlist.png", symbol), watchlist)
		if err == nil {
			_, err = api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
				Peer:     peer,
				Media:    &tg.InputMediaUploadedPhoto{File: file},
				Message:  fmt.Sprintf("📍 %s - %s (POI Zones)", symbol, watchlistTimeframe),
				RandomID: time.Now().UnixNano() + 1,
			})
			if err == nil {
				sentCount++
			}
		}
	} else {
		fmt.Println("   ❌ Watchlist chart capture failed")
	}

	// Send Execution chart
	if len(execution) > 0 {
		fmt.Printf("   ✅ Execution chart: %d bytes\n", len(execution))
		file, err := up.FromBytes(ctx, fmt.Sprintf("%s_execution.png", symbol), execution)
		if err == nil {
			_, err = api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
				Peer:     peer,
				Media:    &tg.InputMediaUploadedPhoto{File: file},
				Message:  fmt.Sprintf("🎯 %s - %s (BOS & Entry)", symbol, ltfTimeframe),
				RandomID: time.Now().UnixNano() + 2,
			})
			if err == nil {
				sentCount++
			}
		}
	} else {
		fmt.Println("   ❌ Execution chart capture failed")
	}

	fmt.Printf("✅ Sent %d chart(s) to Telegram\n", sentCount)
	return nil
}

// formatSampleTradeMessage creates a realistic sample trade notification message with HTML formatting.
func formatSampleTradeMessage(symbol, htfTimeframe, watchlistTimeframe, ltfTimeframe string) string {
	// Sample realistic values
	entryPrice := 0.4523
	stopLoss := 0.4412
	takeProfit := 0.4856
	slDistancePct := (entryPrice - stopLoss) / entryPrice * 100
	tpDistancePct := (takeProfit - entryPrice) / entryPrice * 100
	riskReward := tpDistancePct / slDistancePct
	quantity := 221.5
	amountUSDT := quantity * entryPrice
	riskAmount := amountUSDT * slDistancePct / 100
	potentialProfit := amountUSDT * tpDistancePct / 100

	var sb strings.Builder

	sb.WriteString("🟢 <b>LONG TRADE EXECUTED</b>\n")
	sb.WriteString("━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")

	sb.WriteString(fmt.Sprintf("<b>%s</b> on CoinDCX\n", symbol))
	sb.WriteString(fmt.Sprintf("⏰ %s\n\n", time.Now().UTC().Format("02 Jan 2006, 15:04:05 UTC")))

	sb.WriteString("<b>📍 Entry Details</b>\n")
	sb.WriteString(fmt.Sprintf("├ Entry: <code>%.4f</code>\n", entryPrice))
	sb.WriteString(fmt.Sprintf("├ Stop Loss: <code>%.4f</code> (%.2f%%)\n", stopLoss, slDistancePct))
	sb.WriteString(fmt.Sprintf("└ Take Profit: <code>%.4f</code> (%.2f%%)\n\n", takeProfit, tpDistancePct))

	sb.WriteString("<b>💰 Position</b>\n")
	sb.WriteString(fmt.Sprintf("├ Size: <code>%.4f</code>\n", quantity))
	sb.WriteString(fmt.Sprintf("├ Value: <code>$%.2f</code>\n", amountUSDT))
	sb.WriteString("└ Leverage: <code>1x</code>\n\n")

	sb.WriteString("<b>📈 Risk Metrics</b>\n")
	sb.WriteString(fmt.Sprintf("├ R:R Ratio: <code>1:%.2f</code>\n", riskReward))
	sb.WriteString(fmt.Sprintf("├ Risk: <code>$%.2f</code>\n", riskAmount))
	sb.WriteString(fmt.Sprintf("└ Target: <code>$%.2f</code>\n\n", potentialProfit))

	sb.WriteString("<b>🔍 Context</b>\n")
	sb.WriteString("├ Structure: bullish\n")
	sb.WriteString("├ Pattern: CHOCH\n")
	sb.WriteString("├ Algorithm: structure_break\n")
	sb.WriteString(fmt.Sprintf("└ Timeframes: %s → %s → %s\n\n", htfTimeframe, watchlistTimeframe, ltfTimeframe))

	sb.WriteString(fmt.Sprintf("🎯 <b>Target</b>: <code>%.4f</code> (swing_high)\n", 0.4950))

	return sb.String()
}
