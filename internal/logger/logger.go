// Package logger provides logging configuration for the trading bot.
package logger

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/rs/zerolog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Logger wraps zerolog.Logger with additional context.
type Logger struct {
	zerolog.Logger
	otelWriter *OTelWriter
}

// Config holds logger configuration.
type Config struct {
	Name        string
	Level       string
	LogFile     string
	Console     bool
	MaxBytes    int
	BackupCount int
	// OpenTelemetry/Loki configuration
	LokiEnabled     bool
	LokiEndpoint    string // OTLP endpoint (e.g., https://otlp-gateway-prod-ap-south-1.grafana.net/otlp)
	LokiAuthHeader  string // Pre-encoded Authorization header (Basic xxx)
	LokiBatchSize   int
	LokiFlushPeriod time.Duration
}

// levelFilteredWriter wraps a writer and only forwards logs at INFO level or above.
// This prevents DEBUG logs from being sent to expensive remote endpoints like OTEL/Loki.
type levelFilteredWriter struct {
	writer io.Writer
}

func (w *levelFilteredWriter) Write(p []byte) (n int, err error) {
	// Check if this is a DEBUG log by looking for "DBG" in the output
	// zerolog console format uses "DBG" for debug level
	if bytes.Contains(p, []byte(" DBG ")) || bytes.Contains(p, []byte("\"level\":\"debug\"")) {
		return len(p), nil // Skip DEBUG logs, pretend we wrote them
	}
	return w.writer.Write(p)
}

// New creates a new logger with the given configuration.
func New(cfg Config) *Logger {
	// Parse log level
	level := parseLevel(cfg.Level)

	var writers []io.Writer
	var otelWriter *OTelWriter

	// Console output
	if cfg.Console {
		consoleWriter := zerolog.ConsoleWriter{
			Out:        os.Stdout,
			TimeFormat: "2006-01-02 15:04:05",
		}
		writers = append(writers, consoleWriter)
	}

	// File output with rotation
	if cfg.LogFile != "" {
		// Ensure log directory exists
		logDir := filepath.Dir(cfg.LogFile)
		if err := os.MkdirAll(logDir, 0755); err == nil {
			maxBytes := cfg.MaxBytes
			if maxBytes == 0 {
				maxBytes = 100 * 1024 * 1024 // 100 MB default
			}
			backupCount := cfg.BackupCount
			if backupCount == 0 {
				backupCount = 5
			}

			fileWriter := &lumberjack.Logger{
				Filename:   cfg.LogFile,
				MaxSize:    maxBytes / (1024 * 1024), // Convert to MB
				MaxBackups: backupCount,
				Compress:   true,
			}
			writers = append(writers, fileWriter)
		}
	}

	// OpenTelemetry output to Loki (filtered to INFO and above only)
	if cfg.LokiEnabled && cfg.LokiEndpoint != "" && cfg.LokiAuthHeader != "" {
		otelCfg := OTelConfig{
			Enabled:     true,
			Endpoint:    cfg.LokiEndpoint,
			AuthHeader:  cfg.LokiAuthHeader,
			ServiceName: cfg.Name,
			BatchSize:   cfg.LokiBatchSize,
			FlushPeriod: cfg.LokiFlushPeriod,
		}
		labels := map[string]string{
			"app": "quant-trading",
		}
		var err error
		otelWriter, err = NewOTelWriter(otelCfg, labels)
		if err != nil {
			fmt.Printf("OTel: failed to create writer: %v\n", err)
		} else {
			// Wrap OTEL writer with level filter to skip DEBUG logs
			writers = append(writers, &levelFilteredWriter{writer: otelWriter})
		}
	}

	// Create multi-writer
	var writer io.Writer
	if len(writers) == 0 {
		writer = os.Stdout
	} else if len(writers) == 1 {
		writer = writers[0]
	} else {
		writer = io.MultiWriter(writers...)
	}

	// Create logger
	logger := zerolog.New(writer).
		With().
		Timestamp().
		Str("service", cfg.Name).
		Logger().
		Level(level)

	return &Logger{Logger: logger, otelWriter: otelWriter}
}

// Close closes the logger and flushes any pending logs.
func (l *Logger) Close() {
	if l.otelWriter != nil {
		l.otelWriter.Close()
	}
}

// parseLevel converts a string log level to zerolog.Level.
func parseLevel(level string) zerolog.Level {
	switch level {
	case "DEBUG", "debug":
		return zerolog.DebugLevel
	case "INFO", "info":
		return zerolog.InfoLevel
	case "WARNING", "WARN", "warning", "warn":
		return zerolog.WarnLevel
	case "ERROR", "error":
		return zerolog.ErrorLevel
	default:
		return zerolog.InfoLevel
	}
}

// WithSymbol returns a logger with symbol context.
func (l *Logger) WithSymbol(symbol string) *Logger {
	return &Logger{Logger: l.With().Str("symbol", symbol).Logger(), otelWriter: l.otelWriter}
}

// WithField returns a logger with an additional string field.
func (l *Logger) WithField(key, value string) *Logger {
	return &Logger{Logger: l.With().Str(key, value).Logger(), otelWriter: l.otelWriter}
}

// WithCascade returns a logger with cascade level context.
func (l *Logger) WithCascade(level int, candles int, lookback int) *Logger {
	return &Logger{
		Logger: l.With().
			Int("cascade", level).
			Int("candles", candles).
			Int("lookback", lookback).
			Logger(),
		otelWriter: l.otelWriter,
	}
}
