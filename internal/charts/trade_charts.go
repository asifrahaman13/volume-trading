package charts

import (
	"image/color"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// Colors for chart elements
var (
	ColorBullish    = color.RGBA{R: 76, G: 175, B: 80, A: 255}   // Green
	ColorBearish    = color.RGBA{R: 255, G: 82, B: 82, A: 255}   // Red
	ColorLiquidity  = color.RGBA{R: 255, G: 193, B: 7, A: 255}   // Amber
	ColorPOI        = color.RGBA{R: 33, G: 150, B: 243, A: 255}  // Blue
	ColorBOS        = color.RGBA{R: 156, G: 39, B: 176, A: 255}  // Purple
	ColorEntry      = color.RGBA{R: 255, G: 255, B: 255, A: 255} // White
	ColorStopLoss   = color.RGBA{R: 255, G: 82, B: 82, A: 255}   // Red
	ColorTakeProfit = color.RGBA{R: 76, G: 175, B: 80, A: 255}   // Green
)

// ChartData holds all data needed to render a trade chart.
type ChartData struct {
	Symbol    string
	Timeframe string
	Candles   []models.Candle

	// Optional overlays
	LiquidityZones []Zone
	POIZones       []Zone
	BOSMarkers     []Marker

	// Trade info
	Trade *TradeMarker
}

// TradeChartGenerator generates charts for trade notifications.
type TradeChartGenerator struct {
	renderer *Renderer
}

// NewTradeChartGenerator creates a new trade chart generator.
func NewTradeChartGenerator() *TradeChartGenerator {
	return &TradeChartGenerator{
		renderer: NewRenderer(DefaultConfig()),
	}
}

// GenerateHTFChart generates the higher timeframe chart with liquidation zones.
func (g *TradeChartGenerator) GenerateHTFChart(data ChartData) ([]byte, error) {
	title := data.Symbol + " - " + data.Timeframe + " (Liquidation Zones)"

	return g.renderer.RenderCandlestickChart(
		data.Candles,
		data.LiquidityZones,
		nil, // No BOS markers on HTF
		data.Trade,
		title,
	)
}

// GenerateWatchlistChart generates the watchlist chart with POI zones.
func (g *TradeChartGenerator) GenerateWatchlistChart(data ChartData) ([]byte, error) {
	title := data.Symbol + " - " + data.Timeframe + " (POI Zones)"

	return g.renderer.RenderCandlestickChart(
		data.Candles,
		data.POIZones,
		nil,
		data.Trade,
		title,
	)
}

// GenerateLTFChart generates the lower timeframe execution chart with BOS markers.
func (g *TradeChartGenerator) GenerateLTFChart(data ChartData) ([]byte, error) {
	title := data.Symbol + " - " + data.Timeframe + " (Execution)"

	// Combine all zones
	var allZones []Zone
	allZones = append(allZones, data.POIZones...)

	return g.renderer.RenderCandlestickChart(
		data.Candles,
		allZones,
		data.BOSMarkers,
		data.Trade,
		title,
	)
}

// BuildLiquidityZone creates a Zone from liquidation data.
func BuildLiquidityZone(low, high float64, zoneType string) Zone {
	label := "Liquidity"
	if zoneType != "" {
		label = zoneType
	}
	return Zone{
		Low:   low,
		High:  high,
		Color: ColorLiquidity,
		Label: label,
	}
}

// BuildPOIZone creates a Zone from POI data.
func BuildPOIZone(low, high float64, label string) Zone {
	return Zone{
		Low:   low,
		High:  high,
		Color: ColorPOI,
		Label: label,
	}
}

// BuildBOSMarker creates a Marker for a BOS point.
func BuildBOSMarker(timestamp time.Time, price float64, label string, isBullish bool) Marker {
	markerColor := ColorBearish
	if isBullish {
		markerColor = ColorBullish
	}
	return Marker{
		Time:  timestamp,
		Price: price,
		Label: label,
		Color: markerColor,
		IsUp:  isBullish,
	}
}

// BuildTradeMarker creates trade entry/SL/TP markers.
func BuildTradeMarker(entry, sl, tp float64, side string) *TradeMarker {
	return &TradeMarker{
		Entry:      entry,
		StopLoss:   sl,
		TakeProfit: tp,
		Side:       side,
	}
}
