// Command service_order_manager runs the Order Manager Service for all configured exchanges.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/multiexchange"
	"github.com/asifr/quant-trading/internal/profiling"
	"github.com/asifr/quant-trading/internal/services/order_manager"
	"github.com/asifr/quant-trading/internal/telemetry"
)

func main() {
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		// Default to configs/service_order_manager.yaml if present.
		candidate := filepath.Join(cwd, "configs", "service_order_manager.yaml")
		if _, err := os.Stat(candidate); err == nil {
			cfgPath = candidate
		} else {
			cfgPath = config.FindConfigPath(cwd)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		panic("Failed to load config: " + err.Error())
	}

	// Initialize OpenTelemetry tracing
	tp, err := telemetry.Init(telemetry.Config{
		ServiceName: models.ServiceOrderManager,
		Endpoint:    cfg.Logging.LokiEndpoint,
		AuthHeader:  cfg.Logging.LokiAuthHeader,
		Enabled:     cfg.Logging.LokiEnabled,
	})
	if err != nil {
		panic("Failed to initialize telemetry: " + err.Error())
	}
	defer func() { _ = tp.Shutdown(context.Background()) }()

	// Load multi-exchange credentials
	exchangeNames := cfg.GetEnabledExchangeNames()
	creds, err := config.LoadMultiExchangeCredentials(*envPath, exchangeNames)
	if err != nil {
		panic("Failed to load API credentials: " + err.Error())
	}

	log := logger.New(logger.Config{
		Name:           models.ServiceOrderManager,
		Level:          cfg.Logging.Level,
		LogFile:        models.LogFileOrderManager,
		Console:        true,
		MaxBytes:       cfg.Logging.MaxBytes,
		BackupCount:    cfg.Logging.BackupCount,
		LokiEnabled:    cfg.Logging.LokiEnabled,
		LokiEndpoint:   cfg.Logging.LokiEndpoint,
		LokiAuthHeader: cfg.Logging.LokiAuthHeader,
		LokiBatchSize:  cfg.Logging.LokiBatchSize,
	})
	defer log.Close()
	log.Info().Str("config", cfgPath).Int("exchanges", len(exchangeNames)).Msg("Configuration loaded")

	// Start pprof server for profiling
	profiling.StartServer(6065, log)

	// Create exchange registry
	registry, err := exchange.CreateExchangeRegistry(cfg, creds, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create exchange registry")
	}

	log.Info().Int("exchanges", registry.Count()).Strs("names", registry.Names()).Msg("Exchange registry created")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigChan
		log.Info().Str("signal", sig.String()).Msg("Received shutdown signal")
		cancel()
	}()

	// Create runner for multi-exchange operation
	runner := multiexchange.NewRunner(registry, cfg)

	// Start a trace span for the service lifecycle
	ctx, span := tp.StartSpan(ctx, "service.run",
		telemetry.WithAttributes(
			telemetry.StringAttr("service.name", models.ServiceOrderManager),
			telemetry.IntAttr("exchanges.count", registry.Count()),
		),
	)
	defer span.End()

	// Register order manager service factory
	// Order manager uses SimpleRunnable (no interval parameter)
	err = runner.RegisterService("order_manager", func(
		ctx context.Context,
		api interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		exLog := log.WithField("exchange", exchangeName)
		svc, err := order_manager.NewServiceForExchange(cfg, api, exchangeName, exLog)
		if err != nil {
			return nil, err
		}
		return multiexchange.WrapSimpleRunnable(svc), nil
	})
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to register order_manager service")
	}

	// Run all services (interval is ignored for order_manager as it manages its own timing)
	if err := runner.Run(ctx); err != nil {
		if err == context.Canceled {
			log.Info().Msg("Service shut down gracefully")
		} else {
			log.Fatal().Err(err).Msg("Service failed")
		}
	}
}
