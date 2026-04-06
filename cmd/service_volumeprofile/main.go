// Command service_volumeprofile runs the Volume Profile Service for all configured exchanges.
// This service replaces the Direction and Liquidation services with Volume Profile-based
// zone identification for more professional trading analysis.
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
	volumeprofile "github.com/asifr/quant-trading/internal/services/volumeprofile"
	"github.com/asifr/quant-trading/internal/telemetry"
)

func main() {
	// Parse flags
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	flag.Parse()

	// Find config file
	cfgPath := *configPath
	if cfgPath == "" {
		// Default to configs/service_volumeprofile.yaml near executable or CWD
		exePath, err := os.Executable()
		if err == nil {
			exeDir := filepath.Dir(exePath)
			candidate := filepath.Join(exeDir, "configs", "service_volumeprofile.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(exeDir)
			}
		}
		if cfgPath == "" || cfgPath == "config.yaml" {
			// Try current directory
			cwd, _ := os.Getwd()
			candidate := filepath.Join(cwd, "configs", "service_volumeprofile.yaml")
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
		ServiceName: "volumeprofile",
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

	// Setup logger
	log := logger.New(logger.Config{
		Name:           "volumeprofile",
		Level:          cfg.Logging.Level,
		LogFile:        "logs/service_volumeprofile.log",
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
	profiling.StartServer(6068, log)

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
			telemetry.StringAttr("service.name", models.ServiceVolumeProfile),
			telemetry.IntAttr("exchanges.count", registry.Count()),
		),
	)
	defer span.End()

	// Send a test span immediately to verify connectivity
	_, testSpan := tp.StartSpan(ctx, "service.startup")
	testSpan.SetAttributes(telemetry.StringAttr("status", "initialized"))
	testSpan.End()

	// Register volume profile service factory
	err = runner.RegisterService("volumeprofile", func(
		ctx context.Context,
		api interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		exLog := log.WithField("exchange", exchangeName)
		return volumeprofile.NewServiceForExchange(cfg, api, symbols, exchangeName, exLog)
	})
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to register volume profile service")
	}

	// Run all services
	if err := runner.Run(ctx); err != nil {
		if err == context.Canceled {
			log.Info().Msg("Service shut down gracefully")
		} else {
			log.Fatal().Err(err).Msg("Service failed")
		}
	}
}
