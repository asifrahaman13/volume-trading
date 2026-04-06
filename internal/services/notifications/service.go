// Package notifications provides trade notification services.
package notifications

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/screenshots"
)

// Service handles trade notifications via Telegram.
type Service struct {
	telegram           *repository.TelegramRepository
	config             config.TelegramConfig
	logger             *logger.Logger
	screenshotCapturer *screenshots.Capturer
	mu                 sync.Mutex
}

// Compile-time interface verification
var _ interfaces.NotificationService = (*Service)(nil)

// NewService creates a new notification service.
func NewService(cfg config.TelegramConfig, log *logger.Logger) (*Service, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("telegram notifications not enabled")
	}

	telegramRepo, err := repository.NewTelegramRepository(cfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create telegram repository: %w", err)
	}

	return &Service{
		telegram:           telegramRepo,
		config:             cfg,
		logger:             log,
		screenshotCapturer: screenshots.NewCapturer(cfg.ChartBaseURL),
	}, nil
}

// Start initializes the notification service (connects to Telegram).
func (s *Service) Start(ctx context.Context) error {
	// Start screenshot capturer
	if err := s.screenshotCapturer.Start(ctx); err != nil {
		s.logger.Warn().Err(err).Msg("Failed to start screenshot capturer")
	}

	// Start Telegram connection in background
	go func() {
		if err := s.telegram.Connect(ctx); err != nil {
			s.logger.Error().Err(err).Msg("Telegram connection error")
		}
	}()

	// Wait a bit for connection
	time.Sleep(2 * time.Second)

	s.logger.Info().Msg("📱 Notification service started")
	return nil
}

// Stop shuts down the notification service.
func (s *Service) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.screenshotCapturer != nil {
		s.screenshotCapturer.Stop()
	}

	if s.telegram != nil {
		s.telegram.Close()
	}

	s.logger.Info().Msg("📱 Notification service stopped")
	return nil
}

// NotifyTradeExecution sends a trade execution notification with charts.
func (s *Service) NotifyTradeExecution(ctx context.Context, trade models.TradeNotification) error {
	s.logger.Info().
		Str("symbol", trade.Symbol).
		Str("side", trade.Side).
		Float64("entry", trade.EntryPrice).
		Msg("📤 Sending trade notification")

	// Format the trade message
	message := s.formatTradeMessage(trade)

	// Send message with HTML formatting
	_, err := s.telegram.SendHTMLMessage(ctx, message)
	if err != nil {
		return fmt.Errorf("failed to send message: %w", err)
	}

	// Generate and send chart images
	chartScreenshots := s.generateCharts(ctx, trade)
	if len(chartScreenshots) > 0 {
		photos := make([]models.PhotoInput, len(chartScreenshots))
		for i, ss := range chartScreenshots {
			photos[i] = models.PhotoInput{
				Data:     ss.Data,
				Filename: ss.Filename,
				Caption:  ss.Caption,
			}
		}

		_, err = s.telegram.SendMediaGroup(ctx, photos)
		if err != nil {
			s.logger.Warn().Err(err).Msg("Failed to send chart images")
		}
	}

	s.logger.Info().
		Str("symbol", trade.Symbol).
		Int("charts_sent", len(chartScreenshots)).
		Msg("✅ Trade notification sent")

	return nil
}

// generateCharts captures chart screenshots using headless Chrome.
func (s *Service) generateCharts(ctx context.Context, trade models.TradeNotification) []models.ChartScreenshot {
	var result []models.ChartScreenshot

	if s.screenshotCapturer == nil {
		s.logger.Debug().Msg("Screenshot capturer not available")
		return result
	}

	// Use candle counts from config
	candles := screenshots.ChartCandleCounts{
		HTF:       s.config.HTFChartCandles,
		Watchlist: s.config.WatchlistChartCandles,
		LTF:       s.config.LTFChartCandles,
	}

	s.logger.Debug().
		Str("symbol", trade.Symbol).
		Str("htf_tf", trade.HTFTimeframe).
		Str("watchlist_tf", trade.WatchlistTimeframe).
		Str("ltf_tf", trade.LTFTimeframe).
		Int("htf_candles", candles.HTF).
		Int("watchlist_candles", candles.Watchlist).
		Int("ltf_candles", candles.LTF).
		Msg("Starting chart capture")

	// Capture all three chart types with correct timeframes
	htf, watchlist, execution, err := s.screenshotCapturer.CaptureTradeCharts(
		ctx,
		trade.Symbol,
		trade.HTFTimeframe,
		trade.WatchlistTimeframe,
		trade.LTFTimeframe,
		candles,
	)

	if err != nil {
		s.logger.Warn().Err(err).Msg("Chart capture had errors")
	}

	s.logger.Debug().
		Int("htf_bytes", len(htf)).
		Int("watchlist_bytes", len(watchlist)).
		Int("execution_bytes", len(execution)).
		Msg("Chart capture complete")

	timestamp := time.Now().Format("20060102_150405")

	if len(htf) > 0 {
		result = append(result, models.ChartScreenshot{
			Type:     models.ChartTypeHTF,
			Symbol:   trade.Symbol,
			Data:     htf,
			Filename: fmt.Sprintf("%s_%s_%s.png", trade.Symbol, models.ChartTypeHTF, timestamp),
			Caption:  fmt.Sprintf("📊 %s - %s (Liquidation Zones)", trade.Symbol, trade.HTFTimeframe),
		})
	}

	if len(watchlist) > 0 {
		result = append(result, models.ChartScreenshot{
			Type:     models.ChartTypeWatchlist,
			Symbol:   trade.Symbol,
			Data:     watchlist,
			Filename: fmt.Sprintf("%s_%s_%s.png", trade.Symbol, models.ChartTypeWatchlist, timestamp),
			Caption:  fmt.Sprintf("📍 %s - %s (POI Zones)", trade.Symbol, trade.WatchlistTimeframe),
		})
	}

	if len(execution) > 0 {
		result = append(result, models.ChartScreenshot{
			Type:     models.ChartTypeExecution,
			Symbol:   trade.Symbol,
			Data:     execution,
			Filename: fmt.Sprintf("%s_%s_%s.png", trade.Symbol, models.ChartTypeExecution, timestamp),
			Caption:  fmt.Sprintf("🎯 %s - %s (BOS & Entry)", trade.Symbol, trade.LTFTimeframe),
		})
	}

	return result
}

// formatTradeMessage formats the trade notification message with HTML for Telegram.
func (s *Service) formatTradeMessage(trade models.TradeNotification) string {
	var sb strings.Builder

	// Header with emoji based on side
	if strings.ToLower(trade.Side) == "long" {
		sb.WriteString("🟢 <b>LONG TRADE EXECUTED</b>\n")
	} else {
		sb.WriteString("🔴 <b>SHORT TRADE EXECUTED</b>\n")
	}
	sb.WriteString("━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")

	// Symbol and exchange
	sb.WriteString(fmt.Sprintf("<b>%s</b> on %s\n", trade.Symbol, trade.Exchange))
	sb.WriteString(fmt.Sprintf("⏰ %s\n", trade.Timestamp.Format("02 Jan 2006, 15:04:05 UTC")))
	if trade.TradeID != "" {
		sb.WriteString(fmt.Sprintf("🆔 Order: <code>%s</code>\n", trade.TradeID))
	}
	sb.WriteString("\n")

	// Entry details section
	sb.WriteString("<b>📍 Entry Details</b>\n")
	sb.WriteString(fmt.Sprintf("├ Entry: <code>%.6f</code>\n", trade.EntryPrice))
	sb.WriteString(fmt.Sprintf("├ Stop Loss: <code>%.6f</code> (%.2f%%)\n", trade.StopLoss, trade.SLDistancePct))
	sb.WriteString(fmt.Sprintf("└ Take Profit: <code>%.6f</code> (%.2f%%)\n\n", trade.TakeProfit, trade.TPDistancePct))

	// Position sizing section
	sb.WriteString("<b>💰 Position</b>\n")
	sb.WriteString(fmt.Sprintf("├ Size: <code>%.4f</code>\n", trade.Quantity))
	sb.WriteString(fmt.Sprintf("├ Value: <code>$%.2f</code>\n", trade.AmountUSDT))
	sb.WriteString(fmt.Sprintf("└ Leverage: <code>%dx</code>\n\n", trade.Leverage))

	// Risk metrics section
	sb.WriteString("<b>📈 Risk Metrics</b>\n")
	sb.WriteString(fmt.Sprintf("├ R:R Ratio: <code>1:%.2f</code>\n", trade.RiskRewardRatio))
	sb.WriteString(fmt.Sprintf("├ Risk: <code>$%.2f</code>\n", trade.RiskAmountUSDT))
	sb.WriteString(fmt.Sprintf("└ Target: <code>$%.2f</code>\n\n", trade.PotentialProfit))

	// Orderflow signals section (if present)
	if len(trade.Signals) > 0 {
		sb.WriteString("<b>📊 Orderflow Analysis</b>\n")
		sb.WriteString(fmt.Sprintf("├ Algorithms: <code>%s</code>\n", strings.Join(trade.Signals, ", ")))
		sb.WriteString(fmt.Sprintf("├ Score: <code>%.2f</code>\n", trade.OrderflowScore))

		// Volume data
		if trade.BuyVolume > 0 || trade.SellVolume > 0 {
			sb.WriteString(fmt.Sprintf("├ Buy Vol: <code>%.0f</code>\n", trade.BuyVolume))
			sb.WriteString(fmt.Sprintf("├ Sell Vol: <code>%.0f</code>\n", trade.SellVolume))
			sb.WriteString(fmt.Sprintf("├ Delta: <code>%.0f</code>\n", trade.Delta))
		}

		// Imbalance data
		if trade.ImbalanceCount > 0 {
			sb.WriteString(fmt.Sprintf("├ Imbalances: <code>%d</code> (ratio: %.2f)\n", trade.ImbalanceCount, trade.ImbalanceRatio))
		}

		// Confirmation
		if trade.Confirmation != "" {
			sb.WriteString(fmt.Sprintf("└ Confirmation: %s\n", trade.Confirmation))
		} else {
			sb.WriteString("└ Confirmation: Price Action\n")
		}
		sb.WriteString("\n")
	}

	// Volume Profile context
	if trade.VPLevelType != "" {
		sb.WriteString("<b>📉 Volume Profile</b>\n")
		sb.WriteString(fmt.Sprintf("└ Level: <code>%s</code>\n\n", trade.VPLevelType))
	}

	// Zone info if present
	if trade.POIZoneLow > 0 || trade.POIZoneHigh > 0 {
		sb.WriteString("<b>🎯 Zone</b>\n")
		sb.WriteString(fmt.Sprintf("├ Low: <code>%.6f</code>\n", trade.POIZoneLow))
		sb.WriteString(fmt.Sprintf("└ High: <code>%.6f</code>\n\n", trade.POIZoneHigh))
	}

	// Market context section (only if we have data)
	if trade.MarketStructure != "" || trade.PatternType != "" {
		sb.WriteString("<b>🔍 Context</b>\n")
		if trade.MarketStructure != "" {
			sb.WriteString(fmt.Sprintf("├ Structure: %s\n", trade.MarketStructure))
		}
		if trade.PatternType != "" {
			sb.WriteString(fmt.Sprintf("├ Pattern: %s\n", trade.PatternType))
		}
		if trade.Algorithm != "" {
			sb.WriteString(fmt.Sprintf("├ Algorithm: %s\n", trade.Algorithm))
		}
		if trade.HTFTimeframe != "" || trade.WatchlistTimeframe != "" || trade.LTFTimeframe != "" {
			sb.WriteString(fmt.Sprintf("└ Timeframes: %s → %s → %s\n", trade.HTFTimeframe, trade.WatchlistTimeframe, trade.LTFTimeframe))
		}
	}

	// Liquidity target if present
	if trade.LiquidityTarget > 0 {
		sb.WriteString(fmt.Sprintf("\n🎯 <b>Target</b>: <code>%.6f</code> (%s)\n", trade.LiquidityTarget, trade.LiquidityTargetType))
	}

	return sb.String()
}

// IsEnabled returns whether notifications are enabled.
func (s *Service) IsEnabled() bool {
	return s.config.Enabled && s.telegram != nil && s.telegram.IsConnected()
}
