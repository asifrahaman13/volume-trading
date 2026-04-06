// Package screenshots provides chart screenshot capture using headless Chrome.
package screenshots

import (
	"context"
	"fmt"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/asifr/quant-trading/internal/models"
)

// Capturer captures chart screenshots using headless Chrome.
type Capturer struct {
	baseURL    string
	allocCtx   context.Context
	cancelFunc context.CancelFunc
}

// NewCapturer creates a new screenshot capturer.
func NewCapturer(chartBaseURL string) *Capturer {
	return &Capturer{
		baseURL: chartBaseURL,
	}
}

// Start initializes the headless browser.
func (c *Capturer) Start(ctx context.Context) error {
	allocCtx, cancel := chromedp.NewExecAllocator(ctx,
		append(chromedp.DefaultExecAllocatorOptions[:],
			chromedp.Flag("headless", true),
			chromedp.Flag("disable-gpu", true),
			chromedp.Flag("no-sandbox", true),
			chromedp.Flag("disable-dev-shm-usage", true),
			chromedp.WindowSize(1200, 600),
		)...,
	)
	c.allocCtx = allocCtx
	c.cancelFunc = cancel
	return nil
}

// Stop shuts down the browser.
func (c *Capturer) Stop() {
	if c.cancelFunc != nil {
		c.cancelFunc()
	}
}

// CaptureChart captures a chart screenshot.
// chartType: "liquidation", "watchlist", "execution"
func (c *Capturer) CaptureChart(ctx context.Context, symbol, chartType, timeframe string, candles int) ([]byte, error) {
	if c.allocCtx == nil {
		return nil, fmt.Errorf("capturer not started")
	}

	// Build URL
	url := fmt.Sprintf("%s/static/pages/screenshot.html?symbol=%s&type=%s&timeframe=%s&candles=%d",
		c.baseURL, symbol, chartType, timeframe, candles)

	// Create browser context
	browserCtx, cancel := chromedp.NewContext(c.allocCtx)
	defer cancel()

	// Set timeout
	timeoutCtx, timeoutCancel := context.WithTimeout(browserCtx, 30*time.Second)
	defer timeoutCancel()

	var buf []byte

	// Navigate, wait for screenshot ready, capture
	err := chromedp.Run(timeoutCtx,
		chromedp.Navigate(url),
		// Wait for the screenshot to be ready (data attribute set by JS)
		chromedp.WaitVisible(`body[data-screenshot-ready="true"]`, chromedp.ByQuery),
		chromedp.FullScreenshot(&buf, 100),
	)
	if err != nil {
		return nil, fmt.Errorf("screenshot failed: %w", err)
	}

	return buf, nil
}

// ChartCandleCounts holds the number of candles to display for each chart type.
type ChartCandleCounts struct {
	HTF       int // Candles for HTF/liquidation chart
	Watchlist int // Candles for watchlist/POI chart
	LTF       int // Candles for LTF/execution chart
}

// CaptureTradeCharts captures all three chart types for a trade.
// htfTimeframe: Higher timeframe for liquidation zones (e.g., "4h")
// watchlistTimeframe: Timeframe for POI/CHOCH detection (e.g., "5m")
// ltfTimeframe: Lower timeframe for entry/execution (e.g., "1m")
// candles: Number of candles to display for each chart type
func (c *Capturer) CaptureTradeCharts(ctx context.Context, symbol, htfTimeframe, watchlistTimeframe, ltfTimeframe string, candles ChartCandleCounts) (htf, watchlist, execution []byte, err error) {
	// Apply defaults if not set
	if candles.HTF == 0 {
		candles.HTF = 200
	}
	if candles.Watchlist == 0 {
		candles.Watchlist = 200
	}
	if candles.LTF == 0 {
		candles.LTF = 100
	}

	// HTF with liquidation zones
	htf, err = c.CaptureChart(ctx, symbol, models.ChartTypeLiquidation, htfTimeframe, candles.HTF)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("HTF capture failed: %w", err)
	}

	// Watchlist with POI zones (uses watchlist timeframe, not HTF)
	watchlist, err = c.CaptureChart(ctx, symbol, models.ChartTypeWatchlist, watchlistTimeframe, candles.Watchlist)
	if err != nil {
		return htf, nil, nil, fmt.Errorf("watchlist capture failed: %w", err)
	}

	// LTF execution
	execution, err = c.CaptureChart(ctx, symbol, models.ChartTypeExecution, ltfTimeframe, candles.LTF)
	if err != nil {
		return htf, watchlist, nil, fmt.Errorf("execution capture failed: %w", err)
	}

	return htf, watchlist, execution, nil
}
