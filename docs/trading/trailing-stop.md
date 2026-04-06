# Trailing Stop Loss (TSL)

The Trailing Stop Loss algorithm dynamically adjusts stop loss levels as price moves in favor of the position, locking in profits while allowing the trade to run.

## Overview

TSL activates after a position reaches a minimum profit threshold, then trails price by a fixed percentage, never moving backwards.

## Algorithm

### Activation Phase
```text
For LONG position:
  activationPrice = entryPrice × (1 + activationPercent)
  if currentPrice >= activationPrice:
      TSL is ACTIVE

For SHORT position:
  activationPrice = entryPrice × (1 - activationPercent)
  if currentPrice <= activationPrice:
      TSL is ACTIVE
```

### Trailing Phase
```text
For LONG position (TSL active):
  newSL = currentPrice × (1 - trailPercent)
  if newSL > currentSL:
      currentSL = newSL  // Only move UP

For SHORT position (TSL active):
  newSL = currentPrice × (1 + trailPercent)
  if newSL < currentSL:
      currentSL = newSL  // Only move DOWN
```

## Configuration

```yaml
trailing_stop:
  enabled: true
  activation_percent: 0.5    # Activate after 0.5% profit
  trail_percent: 0.3         # Trail by 0.3%
```

## Example: Long Position

```text
Entry: $100.00
Initial SL: $98.00
Activation: 0.5% → $100.50
Trail: 0.3%

Price Movement:
$100.00 → TSL inactive, SL = $98.00
$100.50 → TSL ACTIVATES, SL = $100.50 × 0.997 = $100.20
$101.00 → SL = $101.00 × 0.997 = $100.70
$100.80 → SL stays at $100.70 (never moves down)
$102.00 → SL = $102.00 × 0.997 = $101.69
$101.50 → SL stays at $101.69
$101.69 → STOPPED OUT at $101.69 (profit locked)
```

## Implementation

```go
type TrailingSL struct {
    EntryPrice        float64
    CurrentSL         float64
    ActivationPercent float64
    TrailPercent      float64
    IsActive          bool
    Side              string  // "long" or "short"
}

func (t *TrailingSL) Update(currentPrice float64) {
    if t.Side == "long" {
        activationPrice := t.EntryPrice * (1 + t.ActivationPercent)
        
        if !t.IsActive && currentPrice >= activationPrice {
            t.IsActive = true
        }
        
        if t.IsActive {
            newSL := currentPrice * (1 - t.TrailPercent)
            if newSL > t.CurrentSL {
                t.CurrentSL = newSL
            }
        }
    }
    // Similar logic for short...
}
```

## Visual Representation

```text
Price
  │         ╱╲
  │        ╱  ╲ Peak
  │       ╱    ╲
  │      ╱      ╲
  │     ╱ TSL    ╲ Stopped out
  │    ╱  Trail   ╲
  │   ╱   ─────────╳
  │  ╱    ↑ TSL follows price up
  │ ╱
  │╱ Entry
  │─────── Initial SL
  └─────────────────────── Time
```

## Benefits

1. **Lock Profits**: As price moves favorably, profits are protected
2. **Let Winners Run**: No fixed take profit limits the upside
3. **Automatic**: No manual intervention needed
4. **Adaptive**: Adjusts to market volatility

## Integration with Order Manager

The Order Manager service polls positions and updates TSL:

```go
func (s *Service) ManagePosition(pos Position) {
    ticker := s.exchange.GetTicker(pos.Symbol)
    
    tsl := &TrailingSL{
        EntryPrice: pos.EntryPrice,
        CurrentSL:  pos.StopLoss,
        // ... config
    }
    
    tsl.Update(ticker.LastPrice)
    
    if tsl.CurrentSL != pos.StopLoss {
        s.exchange.UpdateStopLoss(pos.ID, tsl.CurrentSL)
    }
}
```
