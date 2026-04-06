# Multi-Exchange Architecture

This guide explains how to run trading services across multiple cryptocurrency exchanges simultaneously.

## Overview

The multi-exchange system enables running the same trading services (direction, liquidation, execution, order_manager) across multiple exchanges in parallel. Each exchange runs with its own isolated data (Redis keys are prefixed with the exchange name).

## Configuration

Configure multiple exchanges in your config.yaml:

```yaml
exchanges:
  exchanges:
    - name: coindcx
      enabled: true
      base_url: "https://api.coindcx.com"
      use_futures: true
      symbols:  # Optional: override global symbols for this exchange
        - BTC_USDT
        - ETH_USDT
    - name: binance
      enabled: true
      base_url: "https://fapi.binance.com"
      use_futures: true
      # symbols not set - uses global market.symbols
```

Set environment variables for each exchange:

```bash
COINDCX_API_KEY=your_key
COINDCX_API_SECRET=your_secret
BINANCE_API_KEY=your_key
BINANCE_API_SECRET=your_secret
```

## Usage Example

```go
func main() {
    // Load configuration
    cfg, err := config.Load("config.yaml")
    if err != nil {
        log.Fatal(err)
    }

    // Create logger
    log := logger.New(logger.Config{Name: "trading-bot"})

    // Load credentials for all enabled exchanges
    exchangeNames := cfg.GetEnabledExchangeNames()
    creds, err := config.LoadMultiExchangeCredentials("", exchangeNames)
    if err != nil {
        log.Fatal().Err(err).Msg("Failed to load exchange credentials")
    }

    // Create exchange registry
    registry, err := exchange.CreateExchangeRegistry(cfg, creds, log)
    if err != nil {
        log.Fatal().Err(err).Msg("Failed to create exchange registry")
    }

    log.Info().
        Int("exchanges", registry.Count()).
        Strs("names", registry.Names()).
        Msg("Initialized exchanges")

    // Create multi-exchange runner
    runner := multiexchange.NewRunner(registry, cfg)

    // Register all services
    if err := services.RegisterAllServices(runner, log); err != nil {
        log.Fatal().Err(err).Msg("Failed to register services")
    }

    // Run all services for all exchanges in parallel
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    // Handle shutdown gracefully
    go func() {
        sigCh := make(chan os.Signal, 1)
        signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
        <-sigCh
        log.Info().Msg("Shutting down...")
        cancel()
    }()

    if err := runner.Run(ctx); err != nil {
        log.Error().Err(err).Msg("Runner error")
    }
}
```

## Adding a New Exchange

To add support for a new exchange (e.g., Bybit):

### Step 1: Create the Exchange Implementation

Create `internal/exchange/bybit.go`:

```go
type BybitAPI struct { ... }

func NewBybitAPI(...) *BybitAPI { ... }

type BybitAPIAdapter struct { *BybitAPI }

func NewBybitAPIAdapter(api *BybitAPI) *BybitAPIAdapter { ... }

// Implement all methods from interfaces.ExchangeAPI
```

### Step 2: Register in Factory

Update `internal/exchange/factory.go`:

```go
func NewExchangeAPI(...) (interfaces.ExchangeAPI, error) {
    switch strings.ToLower(exchangeName) {
    case "coindcx":
        ...
    case "bybit":
        api := NewBybitAPI(apiKey, apiSecret, baseURL, log, useFutures)
        return NewBybitAPIAdapter(api), nil
    ...
    }
}
```

### Step 3: Add Configuration and Credentials

```yaml
# config.yaml
exchanges:
  exchanges:
    - name: bybit
      enabled: true
      base_url: "https://api.bybit.com"
      use_futures: true
```

```bash
# .env
BYBIT_API_KEY=your_key
BYBIT_API_SECRET=your_secret
```

That's it! The services will automatically run for the new exchange.

## Redis Key Isolation

Each exchange has its own Redis key prefix to prevent data collision:

| Exchange | Key Pattern |
|----------|-------------|
| CoinDCX | `coindcx:direction:BTCUSDT` |
| Binance | `binance:direction:BTCUSDT` |
| Bybit | `bybit:direction:BTCUSDT` |

## Related Documentation

- [Architecture Overview](./architecture.md)
- [Configuration Reference](./configuration.md)
- [Direction Service](../services/direction.md)
- [Execution Service](../services/execution.md)
