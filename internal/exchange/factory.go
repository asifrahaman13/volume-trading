// Package exchange provides exchange API implementations and factory functions.
package exchange

import (
	"fmt"
	"strings"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
)

// ExchangeInstance represents a configured exchange with its API and metadata.
type ExchangeInstance struct {
	Name       string                 // Exchange identifier
	API        interfaces.ExchangeAPI // The exchange API implementation
	Symbols    []string               // Symbols to trade on this exchange
	UseFutures bool                   // Whether futures trading is enabled
}

// ExchangeRegistry holds all active exchange instances.
type ExchangeRegistry struct {
	instances map[string]*ExchangeInstance
}

// NewExchangeRegistry creates a new exchange registry.
func NewExchangeRegistry() *ExchangeRegistry {
	return &ExchangeRegistry{
		instances: make(map[string]*ExchangeInstance),
	}
}

// Register adds an exchange instance to the registry.
func (r *ExchangeRegistry) Register(instance *ExchangeInstance) {
	r.instances[strings.ToLower(instance.Name)] = instance
}

// Get retrieves an exchange instance by name.
func (r *ExchangeRegistry) Get(name string) (*ExchangeInstance, bool) {
	instance, ok := r.instances[strings.ToLower(name)]
	return instance, ok
}

// GetAll returns all registered exchange instances.
func (r *ExchangeRegistry) GetAll() []*ExchangeInstance {
	result := make([]*ExchangeInstance, 0, len(r.instances))
	for _, instance := range r.instances {
		result = append(result, instance)
	}
	return result
}

// Count returns the number of registered exchanges.
func (r *ExchangeRegistry) Count() int {
	return len(r.instances)
}

// Names returns the names of all registered exchanges.
func (r *ExchangeRegistry) Names() []string {
	names := make([]string, 0, len(r.instances))
	for name := range r.instances {
		names = append(names, name)
	}
	return names
}

// NewExchangeAPI creates a single exchange API instance based on the exchange name.
// This is the factory function that creates the appropriate exchange implementation.
func NewExchangeAPI(exchangeName, baseURL, apiKey, apiSecret string, log *logger.Logger, useFutures bool) (interfaces.ExchangeAPI, error) {
	return NewExchangeAPIWithConfig(exchangeName, baseURL, apiKey, apiSecret, log, useFutures, DefaultHTTPClientConfig())
}

// NewExchangeAPIWithConfig creates a single exchange API instance with custom HTTP settings.
func NewExchangeAPIWithConfig(exchangeName, baseURL, apiKey, apiSecret string, log *logger.Logger, useFutures bool, httpCfg HTTPClientConfig) (interfaces.ExchangeAPI, error) {
	switch strings.ToLower(exchangeName) {
	case "coindcx":
		api := NewCoinDCXAPIWithConfig(apiKey, apiSecret, baseURL, log, useFutures, httpCfg)
		return NewCoinDCXAPIAdapter(api), nil

	// Future exchanges can be added here:
	// case "binance":
	//     api := NewBinanceAPIWithConfig(apiKey, apiSecret, baseURL, log, useFutures, httpCfg)
	//     return NewBinanceAPIAdapter(api), nil

	default:
		return nil, fmt.Errorf("unsupported exchange: %s", exchangeName)
	}
}

// CreateExchangeRegistry creates and populates an exchange registry from configuration.
// This is the main entry point for initializing all configured exchanges.
func CreateExchangeRegistry(
	cfg *config.Config,
	creds *config.MultiExchangeCredentials,
	log *logger.Logger,
) (*ExchangeRegistry, error) {
	registry := NewExchangeRegistry()

	enabledExchanges := cfg.GetEnabledExchanges()
	if len(enabledExchanges) == 0 {
		return nil, fmt.Errorf("no exchanges configured: add exchanges under 'exchanges.exchanges' in config")
	}

	for _, exConfig := range enabledExchanges {
		// Get credentials for this exchange
		exCreds, err := creds.GetCredentialsForExchange(exConfig.Name)
		if err != nil {
			return nil, fmt.Errorf("failed to get credentials for %s: %w", exConfig.Name, err)
		}

		// Create exchange-specific logger
		exLog := log.WithField("exchange", exConfig.Name)

		// Get HTTP config with defaults
		httpCfg := cfg.GetHTTPConfigWithDefaults()

		// Create the exchange API with HTTP config
		api, err := NewExchangeAPIWithConfig(
			exConfig.Name,
			exConfig.BaseURL,
			exCreds.APIKey,
			exCreds.APISecret,
			exLog,
			exConfig.UseFutures,
			HTTPClientConfig{
				MaxIdleConns:        httpCfg.MaxIdleConns,
				MaxIdleConnsPerHost: httpCfg.MaxIdleConnsPerHost,
				MaxConnsPerHost:     httpCfg.MaxConnsPerHost,
				IdleConnTimeoutSecs: httpCfg.IdleConnTimeoutSecs,
				RequestTimeoutSecs:  httpCfg.RequestTimeoutSecs,
			},
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create exchange API for %s: %w", exConfig.Name, err)
		}

		// Determine symbols - use exchange-specific if set, otherwise global
		symbols := exConfig.Symbols
		if len(symbols) == 0 {
			symbols = cfg.Market.Symbols
		}

		// Register the exchange instance
		registry.Register(&ExchangeInstance{
			Name:       exConfig.Name,
			API:        api,
			Symbols:    symbols,
			UseFutures: exConfig.UseFutures,
		})

		log.Info().
			Str("exchange", exConfig.Name).
			Int("symbols", len(symbols)).
			Bool("futures", exConfig.UseFutures).
			Msg("Registered exchange")
	}

	return registry, nil
}

// CreateSingleExchangeAPI is a convenience function for creating a single exchange API.
// Useful for services that only need one exchange at a time.
func CreateSingleExchangeAPI(
	exchangeName string,
	cfg *config.Config,
	apiKey, apiSecret string,
	log *logger.Logger,
	useFutures bool,
) (interfaces.ExchangeAPI, error) {
	// Find the exchange config
	var baseURL string
	for _, ex := range cfg.Exchanges.Exchanges {
		if strings.EqualFold(ex.Name, exchangeName) {
			baseURL = ex.BaseURL
			break
		}
	}

	if baseURL == "" {
		return nil, fmt.Errorf("exchange %s not found in config", exchangeName)
	}

	return NewExchangeAPI(exchangeName, baseURL, apiKey, apiSecret, log, useFutures)
}
