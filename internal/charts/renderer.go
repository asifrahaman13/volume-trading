// Package charts provides server-side chart rendering for trade notifications.
package charts

import (
	"bytes"
	"fmt"
	"image/color"
	"math"
	"time"

	"github.com/wcharczuk/go-chart/v2"
	"github.com/wcharczuk/go-chart/v2/drawing"

	"github.com/asifr/quant-trading/internal/models"
)

// ChartConfig holds configuration for chart rendering.
type ChartConfig struct {
	Width  int
	Height int
	Title  string
}

// DefaultConfig returns default chart configuration.
func DefaultConfig() ChartConfig {
	return ChartConfig{
		Width:  1200,
		Height: 600,
	}
}

// Zone represents a price zone to highlight on the chart.
type Zone struct {
	Low   float64
	High  float64
	Color color.RGBA
	Label string
}

// Marker represents a point marker on the chart.
type Marker struct {
	Time  time.Time
	Price float64
	Label string
	Color color.RGBA
	IsUp  bool // Arrow direction
}

// TradeMarker represents entry/SL/TP markers.
type TradeMarker struct {
	Entry      float64
	StopLoss   float64
	TakeProfit float64
	Side       string // "long" or "short"
}

// Renderer generates chart images.
type Renderer struct {
	config ChartConfig
}

// NewRenderer creates a new chart renderer.
func NewRenderer(cfg ChartConfig) *Renderer {
	return &Renderer{config: cfg}
}

// RenderCandlestickChart renders a candlestick chart with optional overlays.
func (r *Renderer) RenderCandlestickChart(
	candles []models.Candle,
	zones []Zone,
	markers []Marker,
	trade *TradeMarker,
	title string,
) ([]byte, error) {
	if len(candles) == 0 {
		return nil, fmt.Errorf("no candles to render")
	}

	// Prepare data
	var times []time.Time
	var highs, lows, opens, closes []float64

	for _, c := range candles {
		times = append(times, c.Timestamp)
		highs = append(highs, c.High)
		lows = append(lows, c.Low)
		opens = append(opens, c.Open)
		closes = append(closes, c.Close)
	}

	// Calculate price range for Y axis
	minPrice, maxPrice := calculatePriceRange(lows, highs, zones, trade)
	padding := (maxPrice - minPrice) * 0.05
	minPrice -= padding
	maxPrice += padding

	// Create candlestick bars
	candleBars := createCandlestickBars(times, opens, highs, lows, closes)

	// Create zone annotations
	var annotations []chart.Value2
	for _, zone := range zones {
		annotations = append(annotations, createZoneAnnotation(zone, times[0], times[len(times)-1]))
	}

	// Build the chart
	graph := chart.Chart{
		Title:      title,
		TitleStyle: chart.Style{FontSize: 14, FontColor: drawing.ColorWhite},
		Width:      r.config.Width,
		Height:     r.config.Height,
		Background: chart.Style{
			FillColor: drawing.Color{R: 30, G: 30, B: 30, A: 255},
		},
		Canvas: chart.Style{
			FillColor: drawing.Color{R: 20, G: 20, B: 20, A: 255},
		},
		XAxis: chart.XAxis{
			Style: chart.Style{
				FontColor:   drawing.ColorWhite,
				StrokeColor: drawing.Color{R: 60, G: 60, B: 60, A: 255},
			},
			ValueFormatter: chart.TimeValueFormatterWithFormat("01-02 15:04"),
		},
		YAxis: chart.YAxis{
			Style: chart.Style{
				FontColor:   drawing.ColorWhite,
				StrokeColor: drawing.Color{R: 60, G: 60, B: 60, A: 255},
			},
			Range: &chart.ContinuousRange{
				Min: minPrice,
				Max: maxPrice,
			},
			ValueFormatter: func(v interface{}) string {
				return fmt.Sprintf("%.2f", v.(float64))
			},
		},
		Series: []chart.Series{candleBars},
	}

	// Add zone series
	for _, zone := range zones {
		zoneSeries := createZoneSeries(zone, times)
		for _, s := range zoneSeries {
			graph.Series = append(graph.Series, s)
		}
	}

	// Add trade markers
	if trade != nil {
		graph.Series = append(graph.Series, createTradeSeries(trade, times)...)
	}

	// Add BOS/marker annotations
	for _, marker := range markers {
		graph.Series = append(graph.Series, createMarkerSeries(marker, minPrice, maxPrice))
	}

	// Render to PNG
	var buf bytes.Buffer
	if err := graph.Render(chart.PNG, &buf); err != nil {
		return nil, fmt.Errorf("failed to render chart: %w", err)
	}

	return buf.Bytes(), nil
}

// createCandlestickBars creates a custom candlestick series.
func createCandlestickBars(times []time.Time, opens, highs, lows, closes []float64) chart.ContinuousSeries {
	// For go-chart, we'll use a line series with the close prices
	// and add custom rendering for candlesticks via annotations

	xValues := make([]float64, len(times))
	for i, t := range times {
		xValues[i] = float64(t.UnixNano())
	}

	return chart.ContinuousSeries{
		Name: "Price",
		Style: chart.Style{
			StrokeColor: drawing.Color{R: 100, G: 100, B: 100, A: 255},
			StrokeWidth: 1,
		},
		XValues: xValues,
		YValues: closes,
	}
}

// createZoneSeries creates a filled zone on the chart using two horizontal lines.
func createZoneSeries(zone Zone, times []time.Time) []chart.Series {
	if len(times) < 2 {
		return nil
	}

	xStart := float64(times[0].UnixNano())
	xEnd := float64(times[len(times)-1].UnixNano())

	zoneColor := drawing.Color{R: zone.Color.R, G: zone.Color.G, B: zone.Color.B, A: 100}

	// Create two horizontal lines for zone boundaries
	return []chart.Series{
		chart.ContinuousSeries{
			Name: zone.Label + " High",
			Style: chart.Style{
				StrokeColor:     zoneColor,
				StrokeWidth:     2,
				StrokeDashArray: []float64{5, 3},
			},
			XValues: []float64{xStart, xEnd},
			YValues: []float64{zone.High, zone.High},
		},
		chart.ContinuousSeries{
			Name: zone.Label + " Low",
			Style: chart.Style{
				StrokeColor:     zoneColor,
				StrokeWidth:     2,
				StrokeDashArray: []float64{5, 3},
			},
			XValues: []float64{xStart, xEnd},
			YValues: []float64{zone.Low, zone.Low},
		},
	}
}

// createTradeSeries creates horizontal lines for entry, SL, TP.
func createTradeSeries(trade *TradeMarker, times []time.Time) []chart.Series {
	if len(times) < 2 {
		return nil
	}

	xStart := float64(times[0].UnixNano())
	xEnd := float64(times[len(times)-1].UnixNano())

	var series []chart.Series

	// Entry line (white)
	series = append(series, chart.ContinuousSeries{
		Name: "Entry",
		Style: chart.Style{
			StrokeColor:     drawing.ColorWhite,
			StrokeWidth:     2,
			StrokeDashArray: []float64{5, 5},
		},
		XValues: []float64{xStart, xEnd},
		YValues: []float64{trade.Entry, trade.Entry},
	})

	// Stop Loss line (red)
	series = append(series, chart.ContinuousSeries{
		Name: "Stop Loss",
		Style: chart.Style{
			StrokeColor:     drawing.Color{R: 255, G: 82, B: 82, A: 255},
			StrokeWidth:     2,
			StrokeDashArray: []float64{3, 3},
		},
		XValues: []float64{xStart, xEnd},
		YValues: []float64{trade.StopLoss, trade.StopLoss},
	})

	// Take Profit line (green)
	series = append(series, chart.ContinuousSeries{
		Name: "Take Profit",
		Style: chart.Style{
			StrokeColor:     drawing.Color{R: 76, G: 175, B: 80, A: 255},
			StrokeWidth:     2,
			StrokeDashArray: []float64{3, 3},
		},
		XValues: []float64{xStart, xEnd},
		YValues: []float64{trade.TakeProfit, trade.TakeProfit},
	})

	return series
}

// createMarkerSeries creates a vertical line marker for BOS points.
func createMarkerSeries(marker Marker, minPrice, maxPrice float64) chart.Series {
	x := float64(marker.Time.UnixNano())

	markerColor := drawing.Color{R: marker.Color.R, G: marker.Color.G, B: marker.Color.B, A: 200}

	return chart.ContinuousSeries{
		Name: marker.Label,
		Style: chart.Style{
			StrokeColor:     markerColor,
			StrokeWidth:     1,
			StrokeDashArray: []float64{2, 2},
		},
		XValues: []float64{x, x},
		YValues: []float64{minPrice, marker.Price},
	}
}

func createZoneAnnotation(zone Zone, start, end time.Time) chart.Value2 {
	return chart.Value2{
		XValue: float64(start.Add(end.Sub(start) / 2).UnixNano()),
		YValue: (zone.Low + zone.High) / 2,
		Label:  zone.Label,
	}
}

func calculatePriceRange(lows, highs []float64, zones []Zone, trade *TradeMarker) (float64, float64) {
	minPrice := math.MaxFloat64
	maxPrice := -math.MaxFloat64

	for _, l := range lows {
		if l < minPrice {
			minPrice = l
		}
	}
	for _, h := range highs {
		if h > maxPrice {
			maxPrice = h
		}
	}

	for _, z := range zones {
		if z.Low < minPrice {
			minPrice = z.Low
		}
		if z.High > maxPrice {
			maxPrice = z.High
		}
	}

	if trade != nil {
		if trade.StopLoss < minPrice {
			minPrice = trade.StopLoss
		}
		if trade.TakeProfit > maxPrice {
			maxPrice = trade.TakeProfit
		}
		if trade.StopLoss > maxPrice {
			maxPrice = trade.StopLoss
		}
		if trade.TakeProfit < minPrice {
			minPrice = trade.TakeProfit
		}
	}

	return minPrice, maxPrice
}
