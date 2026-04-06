// Package logger provides OpenTelemetry integration for centralized logging to Grafana Loki.
package logger

import (
	"bytes"
	"context"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// OTelConfig holds configuration for OpenTelemetry logging.
type OTelConfig struct {
	Enabled     bool
	Endpoint    string // Grafana Cloud OTLP endpoint (e.g., https://otlp-gateway-prod-ap-south-1.grafana.net/otlp)
	AuthHeader  string // Pre-encoded Authorization header value (Basic xxx)
	ServiceName string // Service name for resource attributes
	BatchSize   int
	FlushPeriod time.Duration
}

// OTelWriter implements io.Writer for sending logs via OpenTelemetry to Loki.
// Batching is handled by the OpenTelemetry SDK's BatchProcessor.
type OTelWriter struct {
	config      OTelConfig
	provider    *sdklog.LoggerProvider
	logger      log.Logger
	extraLabels map[string]string
}

// NewOTelWriter creates a new OpenTelemetry log writer for Grafana Loki.
func NewOTelWriter(config OTelConfig, extraLabels map[string]string) (*OTelWriter, error) {
	if config.BatchSize == 0 {
		config.BatchSize = 100
	}
	if config.FlushPeriod == 0 {
		config.FlushPeriod = 5 * time.Second
	}

	ctx := context.Background()

	// Create OTLP HTTP exporter for logs
	// Endpoint should be like: https://otlp-gateway-prod-ap-south-1.grafana.net/otlp
	exporter, err := otlploghttp.New(ctx,
		otlploghttp.WithEndpointURL(config.Endpoint+"/v1/logs"),
		otlploghttp.WithHeaders(map[string]string{
			"Authorization": config.AuthHeader,
		}),
	)
	if err != nil {
		return nil, err
	}

	// Create resource with service information
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(config.ServiceName),
		),
	)
	if err != nil {
		return nil, err
	}

	// Create log provider with batch processor
	provider := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(
			sdklog.NewBatchProcessor(exporter,
				sdklog.WithMaxQueueSize(config.BatchSize*10),
				sdklog.WithExportMaxBatchSize(config.BatchSize),
				sdklog.WithExportInterval(config.FlushPeriod),
			),
		),
	)

	w := &OTelWriter{
		config:      config,
		provider:    provider,
		logger:      provider.Logger(config.ServiceName),
		extraLabels: extraLabels,
	}

	return w, nil
}

// Write implements io.Writer.
func (w *OTelWriter) Write(p []byte) (n int, err error) {
	body := string(bytes.TrimSpace(p))
	if body == "" {
		return len(p), nil
	}

	// Create a log record
	ctx := context.Background()
	var record log.Record
	record.SetTimestamp(time.Now())
	record.SetBody(log.StringValue(body))

	// Add extra labels as attributes
	attrs := make([]log.KeyValue, 0, len(w.extraLabels))
	for k, v := range w.extraLabels {
		attrs = append(attrs, log.String(k, v))
	}
	record.AddAttributes(attrs...)

	// Emit the log record
	w.logger.Emit(ctx, record)

	return len(p), nil
}

// Flush forces a flush of buffered logs.
func (w *OTelWriter) Flush() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = w.provider.ForceFlush(ctx)
}

// Close stops the writer and flushes remaining logs.
func (w *OTelWriter) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return w.provider.Shutdown(ctx)
}
