package exchange

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/asifr/quant-trading/internal/logger"
)

type marketDetailsCache struct {
	log *logger.Logger

	mu     sync.Mutex
	loaded bool
	bySym  map[string]marketDetail
}

type marketDetail struct {
	Symbol     string           `json:"symbol"`
	Instrument marketInstrument `json:"instrument"`
}

type marketInstrument struct {
	Pair              string  `json:"pair"`
	PriceIncrement    float64 `json:"price_increment"`
	QuantityIncrement float64 `json:"quantity_increment"`
}

func newMarketDetailsCache(log *logger.Logger) *marketDetailsCache {
	return &marketDetailsCache{
		log:   log,
		bySym: make(map[string]marketDetail),
	}
}

func (c *marketDetailsCache) loadIfNeeded() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loaded {
		return nil
	}

	// Determine executable dir for resilient relative lookups.
	exeDir := ""
	if exePath, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exePath)
	}

	paths := []string{
		// Repo-local canonical location (this repo has it at /static).
		filepath.Join("static", "markets_details.json"),
		// If running from a built binary in /bin, allow ../static relative to executable.
		filepath.Join(exeDir, "static", "markets_details.json"),
		filepath.Join(exeDir, "..", "static", "markets_details.json"),
		// Legacy/alt: internal location (keep for compatibility).
		filepath.Join("internal", "exchange", "static", "markets_details.json"),
		// Match your current workspace layout: quant-trading and scalping are siblings
		filepath.Join("..", "scalping", "src", "bot", "static", "markets_details.json"),
		// Fallbacks
		filepath.Join("..", "..", "scalping", "src", "bot", "static", "markets_details.json"),
	}

	var data []byte
	var lastErr error
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err == nil {
			data = b
			lastErr = nil
			break
		}
		lastErr = err
	}
	if lastErr != nil {
		return lastErr
	}

	var arr []marketDetail
	if err := json.Unmarshal(data, &arr); err != nil {
		return err
	}

	for _, md := range arr {
		// Index by both:
		// - md.Symbol (e.g. BTCUSDT)
		// - md.Instrument.Pair (e.g. B-BTC_USDT)
		if md.Symbol != "" {
			c.bySym[md.Symbol] = md
		}
		if md.Instrument.Pair != "" {
			c.bySym[md.Instrument.Pair] = md
		}
	}

	c.loaded = true
	c.log.Debug().Int("symbols", len(c.bySym)).Msg("Loaded markets_details cache")
	return nil
}

func (c *marketDetailsCache) get(symbol string) (marketDetail, error) {
	if err := c.loadIfNeeded(); err != nil {
		return marketDetail{}, err
	}
	if md, ok := c.bySym[symbol]; ok {
		return md, nil
	}
	return marketDetail{}, errors.New("symbol not found in markets_details")
}
