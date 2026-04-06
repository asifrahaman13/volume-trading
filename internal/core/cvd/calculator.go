// Package cvd provides Cumulative Volume Delta calculation from aggTrades data.
package cvd

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
)

// Calculator calculates CVD from footprint candles.
type Calculator struct {
	provider interfaces.OrderflowDataProvider
}

// Compile-time interface verification
var _ interfaces.CVDCalculator = (*Calculator)(nil)

// NewCalculator creates a new CVD calculator.
func NewCalculator(provider interfaces.OrderflowDataProvider) *Calculator {
	return &Calculator{provider: provider}
}

// Calculate computes CVD from footprint candles.
func (c *Calculator) Calculate(candles []models.FootprintCandle) *models.CVDResult {
	if len(candles) == 0 {
		return nil
	}

	result := &models.CVDResult{
		Points: make([]models.CVDPoint, 0, len(candles)),
	}

	var cvd float64
	var maxCVD, minCVD float64
	var totalBuy, totalSell float64

	for i, candle := range candles {
		delta := candle.BuyVolume - candle.SellVolume
		cvd += delta

		if i == 0 {
			result.StartTime = candle.Timestamp
			maxCVD = cvd
			minCVD = cvd
		}

		if cvd > maxCVD {
			maxCVD = cvd
		}
		if cvd < minCVD {
			minCVD = cvd
		}

		totalBuy += candle.BuyVolume
		totalSell += candle.SellVolume

		result.Points = append(result.Points, models.CVDPoint{
			Time:      candle.Timestamp,
			Timestamp: candle.Timestamp.Unix(),
			Delta:     delta,
			CVD:       cvd,
			BuyVol:    candle.BuyVolume,
			SellVol:   candle.SellVolume,
		})

		result.EndTime = candle.Timestamp
	}

	result.TotalDelta = cvd
	result.MaxCVD = maxCVD
	result.MinCVD = minCVD
	result.TotalBuyVol = totalBuy
	result.TotalSellVol = totalSell

	totalVol := totalBuy + totalSell
	if totalVol > 0 {
		result.BuyDominance = totalBuy / totalVol
		result.SellDominance = totalSell / totalVol
	}

	return result
}

// CalculateFromProvider fetches footprint candles and calculates CVD.
func (c *Calculator) CalculateFromProvider(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) (*models.CVDResult, error) {
	candles, err := c.provider.FetchFootprintCandles(ctx, symbol, timeframe, limit, endTime)
	if err != nil {
		return nil, err
	}

	result := c.Calculate(candles)
	if result != nil {
		result.Symbol = symbol
		result.Timeframe = timeframe.String()
	}

	return result, nil
}

// CalculateFromTime calculates CVD starting from a specific time (e.g., impulsive move end).
func (c *Calculator) CalculateFromTime(ctx context.Context, symbol string, timeframe time.Duration, startTime time.Time) (*models.CVDResult, error) {
	candleCount := int(time.Since(startTime) / timeframe)
	if candleCount < 10 {
		candleCount = 10
	}
	if candleCount > 500 {
		candleCount = 500
	}

	candles, err := c.provider.FetchFootprintCandles(ctx, symbol, timeframe, candleCount, time.Now())
	if err != nil {
		return nil, err
	}

	filtered := make([]models.FootprintCandle, 0)
	for _, candle := range candles {
		if candle.Timestamp.After(startTime) || candle.Timestamp.Equal(startTime) {
			filtered = append(filtered, candle)
		}
	}

	result := c.Calculate(filtered)
	if result != nil {
		result.Symbol = symbol
		result.Timeframe = timeframe.String()
	}

	return result, nil
}

// IsBullishDivergence checks if price is falling but CVD is rising (bullish signal).
func IsBullishDivergence(r *models.CVDResult, priceChange float64) bool {
	if len(r.Points) < 2 {
		return false
	}
	return priceChange < 0 && r.TotalDelta > 0
}

// IsBearishDivergence checks if price is rising but CVD is falling (bearish signal).
func IsBearishDivergence(r *models.CVDResult, priceChange float64) bool {
	if len(r.Points) < 2 {
		return false
	}
	return priceChange > 0 && r.TotalDelta < 0
}

// GetTrend returns the CVD trend direction using constants.
func GetTrend(r *models.CVDResult) string {
	if r.TotalDelta > 0 {
		return models.CVDDirectionBullish
	} else if r.TotalDelta < 0 {
		return models.CVDDirectionBearish
	}
	return models.CVDDirectionNeutral
}

// GetStrength returns the CVD strength as a percentage (0-100).
func GetStrength(r *models.CVDResult) float64 {
	cvdRange := r.MaxCVD - r.MinCVD
	if cvdRange == 0 {
		return 0
	}

	midpoint := (r.MaxCVD + r.MinCVD) / 2
	deviation := r.TotalDelta - midpoint
	strength := (deviation / (cvdRange / 2)) * 100

	if strength < -100 {
		strength = -100
	}
	if strength > 100 {
		strength = 100
	}

	return strength
}

// CheckBuyConfirmation checks if CVD confirms a BUY setup.
// Requires BOTH: positive slope (momentum) AND positive absolute CVD (buyers in control).
func CheckBuyConfirmation(r *models.CVDResult, lookback int) *models.CVDConfirmation {
	conf := calculateSlope(r, lookback)
	// For LONG: slope must be positive AND absolute CVD must be positive (buyers dominating)
	conf.IsValid = conf.Slope > 0 && conf.EndCVD > 0
	return conf
}

// CheckSellConfirmation checks if CVD confirms a SELL setup.
// Requires BOTH: negative slope (momentum) AND negative absolute CVD (sellers in control).
func CheckSellConfirmation(r *models.CVDResult, lookback int) *models.CVDConfirmation {
	conf := calculateSlope(r, lookback)
	// For SHORT: slope must be negative AND absolute CVD must be negative (sellers dominating)
	conf.IsValid = conf.Slope < 0 && conf.EndCVD < 0
	return conf
}

// CheckConfirmation checks if CVD confirms the given direction.
func CheckConfirmation(r *models.CVDResult, direction string, lookback int) *models.CVDConfirmation {
	switch direction {
	case models.TradeSideLong, models.DirectionBullish, models.OrderSideBuy:
		return CheckBuyConfirmation(r, lookback)
	case models.TradeSideShort, models.DirectionBearish, models.OrderSideSell:
		return CheckSellConfirmation(r, lookback)
	default:
		return &models.CVDConfirmation{IsValid: false, Direction: models.CVDDirectionUnknown}
	}
}

// calculateSlope calculates the CVD slope over the lookback period.
func calculateSlope(r *models.CVDResult, lookback int) *models.CVDConfirmation {
	if len(r.Points) < 2 {
		return &models.CVDConfirmation{
			IsValid:      false,
			Slope:        0,
			Direction:    models.CVDDirectionNeutral,
			LookbackUsed: 0,
		}
	}

	actualLookback := lookback
	if actualLookback >= len(r.Points) {
		actualLookback = len(r.Points) - 1
	}
	if actualLookback < 1 {
		actualLookback = 1
	}

	currentIdx := len(r.Points) - 1
	startIdx := currentIdx - actualLookback

	endCVD := r.Points[currentIdx].CVD
	startCVD := r.Points[startIdx].CVD

	slope := (endCVD - startCVD) / float64(actualLookback)

	direction := models.CVDDirectionNeutral
	if slope > 0 {
		direction = models.CVDDirectionBullish
	} else if slope < 0 {
		direction = models.CVDDirectionBearish
	}

	return &models.CVDConfirmation{
		Slope:        slope,
		Direction:    direction,
		LookbackUsed: actualLookback,
		StartCVD:     startCVD,
		EndCVD:       endCVD,
	}
}
