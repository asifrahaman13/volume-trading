// Command fetch-markets fetches market instrument data from CoinDCX for all configured symbols
// and saves it to markets_details.json.
//
// Usage:
//
//	go run ./cmd/cli/fetch-markets
//	go run ./cmd/cli/fetch-markets --output data/markets.json
//	go run ./cmd/cli/fetch-markets --config configs/swing/shared.yaml --concurrency 100
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/models"
)

// MarketDataFetcher defines the interface for fetching market data.
type MarketDataFetcher interface {
	FetchSymbol(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error)
	FetchAll(ctx context.Context, symbols []string) ([]*models.InstrumentDataWrapper, error)
}

// CoinDCXFetcher implements MarketDataFetcher using the CoinDCX API.
type CoinDCXFetcher struct {
	api         *exchange.CoinDCXAPI
	concurrency int
}

// NewCoinDCXFetcher creates a new CoinDCX market data fetcher.
func NewCoinDCXFetcher(concurrency int) *CoinDCXFetcher {
	// No auth needed for public endpoints, use nil logger
	api := exchange.NewCoinDCXAPI("", "", "https://api.coindcx.com", nil, true)
	return &CoinDCXFetcher{
		api:         api,
		concurrency: concurrency,
	}
}

// FetchSymbol fetches market data for a single symbol.
func (f *CoinDCXFetcher) FetchSymbol(ctx context.Context, symbol string) (*models.InstrumentDataWrapper, error) {
	data, err := f.api.GetInstrumentData(ctx, symbol)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// FetchAll fetches market data for all symbols concurrently.
func (f *CoinDCXFetcher) FetchAll(ctx context.Context, symbols []string) ([]*models.InstrumentDataWrapper, error) {
	var (
		results   = make([]*models.InstrumentDataWrapper, 0, len(symbols))
		resultsMu sync.Mutex
		wg        sync.WaitGroup
		semaphore = make(chan struct{}, f.concurrency)
	)

	for _, symbol := range symbols {
		wg.Add(1)
		go func(sym string) {
			defer wg.Done()

			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			data, err := f.FetchSymbol(ctx, sym)
			if err != nil {
				fmt.Printf("❌ Failed to fetch %s: %v\n", sym, err)
				return
			}

			fmt.Printf("✅ Fetched data for %s\n", sym)

			resultsMu.Lock()
			results = append(results, data)
			resultsMu.Unlock()
		}(symbol)
	}

	wg.Wait()
	return results, nil
}

// ResultSaver defines the interface for saving results.
type ResultSaver interface {
	Save(data []*models.InstrumentDataWrapper, outputPath string) error
}

// JSONSaver saves results to a JSON file.
type JSONSaver struct{}

// Save writes the instrument data to a JSON file.
func (s *JSONSaver) Save(data []*models.InstrumentDataWrapper, outputPath string) error {
	file, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(data); err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}

	return nil
}

func main() {
	// Parse flags
	configPath := flag.String("config", "", "Path to shared.yaml config file")
	outputPath := flag.String("output", "markets_details.json", "Output file path")
	concurrency := flag.Int("concurrency", 50, "Number of concurrent requests")
	flag.Parse()

	// Find config file
	cfgPath := *configPath
	if cfgPath == "" {
		// Try to find config relative to executable or current directory
		candidates := []string{
			"configs/swing/shared.yaml",
			"configs/intraday/shared.yaml",
			"configs/scalping/shared.yaml",
			"../configs/swing/shared.yaml",
			"../../configs/swing/shared.yaml",
		}

		for _, candidate := range candidates {
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
				break
			}
		}

		if cfgPath == "" {
			fmt.Println("❌ Could not find configs/*/shared.yaml")
			fmt.Println("   Please specify with --config flag")
			os.Exit(1)
		}
	}

	// Load configuration
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Printf("❌ Failed to load config: %v\n", err)
		os.Exit(1)
	}

	symbols := cfg.Market.Symbols
	if len(symbols) == 0 {
		fmt.Println("❌ No symbols found in config")
		os.Exit(1)
	}

	fmt.Printf("🚀 Starting to fetch market data for %d symbols...\n", len(symbols))

	// Create fetcher and fetch all symbols
	ctx := context.Background()
	fetcher := NewCoinDCXFetcher(*concurrency)

	startTime := time.Now()
	results, err := fetcher.FetchAll(ctx, symbols)
	if err != nil {
		fmt.Printf("❌ Fetch failed: %v\n", err)
		os.Exit(1)
	}
	elapsed := time.Since(startTime)

	// Save results
	saver := &JSONSaver{}
	if err := saver.Save(results, *outputPath); err != nil {
		fmt.Printf("❌ Failed to save results: %v\n", err)
		os.Exit(1)
	}

	// Get absolute path for display
	absPath, _ := filepath.Abs(*outputPath)

	fmt.Println()
	fmt.Printf("✅ Completed! Successfully fetched %d/%d symbols in %v\n", len(results), len(symbols), elapsed.Round(time.Millisecond))
	fmt.Printf("📄 Data saved to: %s\n", absPath)
}
