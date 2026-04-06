// Command service_orderflow runs the Orderflow Service.
// It monitors orderflow patterns for symbols at key VP levels and publishes trade signals.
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
	"github.com/asifr/quant-trading/internal/services/orderflow"
	"github.com/asifr/quant-trading/internal/telemetry"
)

func main() {
	// Parse flags
	configPath := flag.String("config", "", "Path to service config YAML")
	envPath := flag.String("env", "", "Path to .env file")
	flag.Parse()

	// Find config file
	cfgPath := *configPath
	if cfgPath == "" {
		exePath, err := os.Executable()
		if err == nil {
			exeDir := filepath.Dir(exePath)
			candidate := filepath.Join(exeDir, "configs", "service_orderflow.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(exeDir)
			}
		}
		if cfgPath == "" || cfgPath == "config.yaml" {
			cwd, _ := os.Getwd()
			candidate := filepath.Join(cwd, "configs", "scalping", "service_orderflow.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(cwd)
			}
		}
	}

	// Load configuration
	cfg, err := config.Load(cfgPath)
	if err != nil {
		panic("Failed to load config: " + err.Error())
	}

	// Initialize OpenTelemetry tracing
	tp, err := telemetry.Init(telemetry.Config{
		ServiceName: models.ServiceOrderflow,
		Endpoint:    cfg.Logging.LokiEndpoint,
		AuthHeader:  cfg.Logging.LokiAuthHeader,
		Enabled:     cfg.Logging.LokiEnabled,
	})
	if err != nil {
		panic("Failed to initialize telemetry: " + err.Error())
	}
	defer func() { _ = tp.Shutdown(context.Background()) }()

	// Load exchange credentials
	exchangeNames := cfg.GetEnabledExchangeNames()
	creds, err := config.LoadMultiExchangeCredentials(*envPath, exchangeNames)
	if err != nil {
		panic("Failed to load API credentials: " + err.Error())
	}

	// Setup logger
	log := logger.New(logger.Config{
		Name:           models.ServiceOrderflow,
		Level:          cfg.Logging.Level,
		LogFile:        models.LogFileOrderflow,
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

	// Setup context with cancellation
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle shutdown signals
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
			telemetry.StringAttr("service.name", models.ServiceOrderflow),
			telemetry.IntAttr("exchanges.count", registry.Count()),
		),
	)
	defer span.End()

	// Register orderflow service factory
	err = runner.RegisterService("orderflow", func(
		ctx context.Context,
		api interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		exLog := log.WithField("exchange", exchangeName)
		return orderflow.NewService(cfg, api, exchangeName, exLog)
	})
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to register orderflow service")
	}

	// Run service (interval doesn't matter for orderflow - it's event-driven)
	if err := runner.RunWithInterval(ctx, 60); err != nil {
		if err == context.Canceled {
			log.Info().Msg("Service shut down gracefully")
		} else {
			log.Fatal().Err(err).Msg("Service failed")
		}
	}
}
