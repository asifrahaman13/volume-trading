// Command service_execution runs the Execution Service for all configured exchanges.
// It monitors symbols from the watchlist and places market orders on LTF confirmation.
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
	"github.com/asifr/quant-trading/internal/services/execution"
	"github.com/asifr/quant-trading/internal/services/notifications"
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
		exePath, err := os.Executable()
		if err == nil {
			exeDir := filepath.Dir(exePath)
			candidate := filepath.Join(exeDir, "configs", "service_execution.yaml")
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
			} else {
				cfgPath = config.FindConfigPath(exeDir)
			}
		}
		if cfgPath == "" || cfgPath == "config.yaml" {
			cwd, _ := os.Getwd()
			candidate := filepath.Join(cwd, "configs", "service_execution.yaml")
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
		ServiceName: models.ServiceExecution,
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
		Name:           models.ServiceExecution,
		Level:          cfg.Logging.Level,
		LogFile:        models.LogFileExecution,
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
	profiling.StartServer(6061, log)

	// Initialize notification service (if Telegram is configured)
	var notificationSvc *notifications.Service
	if cfg.Telegram.Enabled {
		var err error
		notificationSvc, err = notifications.NewService(cfg.Telegram, log)
		if err != nil {
			log.Warn().Err(err).Msg("Failed to create notification service - notifications disabled")
		} else {
			log.Info().Msg("📱 Telegram notifications enabled")
		}
	} else {
		log.Debug().Msg("Telegram notifications not configured")
	}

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

	// Start notification service if available
	if notificationSvc != nil {
		if err := notificationSvc.Start(ctx); err != nil {
			log.Warn().Err(err).Msg("Failed to start notification service")
			notificationSvc = nil
		}
		defer func() {
			if notificationSvc != nil {
				_ = notificationSvc.Stop()
			}
		}()
	}

	// Create runner for multi-exchange operation
	runner := multiexchange.NewRunner(registry, cfg)

	// Start a trace span for the service lifecycle
	ctx, span := tp.StartSpan(ctx, "service.run",
		telemetry.WithAttributes(
			telemetry.StringAttr("service.name", models.ServiceExecution),
			telemetry.IntAttr("exchanges.count", registry.Count()),
		),
	)
	defer span.End()

	// Register execution service factory
	err = runner.RegisterService("execution", func(
		ctx context.Context,
		api interfaces.ExchangeAPI,
		exchangeName string,
		symbols []string,
		cfg *config.Config,
	) (multiexchange.Runnable, error) {
		exLog := log.WithField("exchange", exchangeName)
		svc, err := execution.NewServiceForExchange(cfg, api, symbols, exchangeName, exLog)
		if err != nil {
			return nil, err
		}
		// Inject notification service
		if notificationSvc != nil {
			svc.SetNotificationService(notificationSvc)
		}
		return svc, nil
	})
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to register execution service")
	}

	// Run all services (real-time pub/sub mode)
	if err := runner.RunWithInterval(ctx, 0); err != nil {
		if err == context.Canceled {
			log.Info().Msg("Service shut down gracefully")
		} else {
			log.Fatal().Err(err).Msg("Service failed")
		}
	}
}
