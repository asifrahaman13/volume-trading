package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/telemetry"
	_ "github.com/asifr/quant-trading/server/docs"
	"github.com/asifr/quant-trading/server/handlers"
	"github.com/asifr/quant-trading/server/handlers/market"
	"github.com/asifr/quant-trading/server/routes"
	ws "github.com/asifr/quant-trading/server/websocket"
)

// @title Quant Trading API
// @version 1.1.1
// @description Algorithmic trading API for cryptocurrency futures using market structure analysis.
// @description Provides market data, liquidation zones, watchlist management, trade execution, and account information.

// @contact.name API Support
// @contact.url https://github.com/asifrahaman13/quant-trading

// @license.name MIT
// @license.url https://opensource.org/licenses/MIT

// @host localhost:3000
// @BasePath /api

// @schemes http https

// @securityDefinitions.apikey ApiKeyAuth
// @in query
// @name exchange

//go:embed static/*
var staticFiles embed.FS

var srvLog *logger.Logger

func main() {
	loadEnv()

	port := flag.Int("port", 3000, "Port to serve on")
	docsDir := flag.String("docs", "docs", "Documentation directory")
	rootDir := flag.String("root", ".", "Root directory for README, etc.")
	flag.Parse()

	// Get current trading profile
	tradingProfile := os.Getenv("TRADING_PROFILE")
	if tradingProfile == "" {
		tradingProfile = "swing"
	}

	// Load all service configs to get timeframe settings
	volumeProfileCfg, err := config.Load("configs/service_volumeprofile.yaml")
	if err != nil {
		fmt.Printf("Warning: failed to load volume profile config: %v\n", err)
	}

	watchlistCfg, err := config.Load("configs/service_watchlist.yaml")
	if err != nil {
		fmt.Printf("Warning: failed to load watchlist config: %v\n", err)
	}

	executionCfg, err := config.Load("configs/service_execution.yaml")
	if err != nil {
		fmt.Printf("Warning: failed to load execution config: %v\n", err)
	}

	// Use shared config for Redis/logging settings
	cfg := volumeProfileCfg
	if cfg == nil {
		cfg = watchlistCfg
	}
	if cfg == nil {
		cfg = &config.Config{
			Market: config.MarketConfig{Symbols: []string{"BTCUSDT", "ETHUSDT"}},
			Redis:  config.RedisConfig{Host: "localhost", Port: 6379, KeyPrefix: "quant_go"},
		}
	}

	// Load shared config for Binance rate limits (profile-specific)
	sharedCfgPath := fmt.Sprintf("configs/%s/shared.yaml", tradingProfile)
	sharedCfg, err := config.Load(sharedCfgPath)
	if err != nil {
		fmt.Printf("Warning: failed to load shared config from %s: %v\n", sharedCfgPath, err)
	}
	binanceRateLimit := 7.0 // Default
	if sharedCfg != nil {
		binanceCfg := sharedCfg.GetBinanceConfigWithDefaults()
		binanceRateLimit = binanceCfg.RateLimitPerSec
	}

	// Build profile config from loaded configs
	profileConfig := buildProfileConfig(tradingProfile, volumeProfileCfg, watchlistCfg, executionCfg)

	// Initialize OpenTelemetry tracing
	tp, err := telemetry.Init(telemetry.Config{
		ServiceName: models.ServiceWebServer,
		Endpoint:    cfg.Logging.LokiEndpoint,
		AuthHeader:  cfg.Logging.LokiAuthHeader,
		Enabled:     cfg.Logging.LokiEnabled,
	})
	if err != nil {
		fmt.Printf("Warning: failed to initialize telemetry: %v\n", err)
	}

	// Setup structured logger
	srvLog = logger.New(logger.Config{
		Name:           models.ServiceWebServer,
		Level:          cfg.Logging.Level,
		LogFile:        models.LogFileWebServer,
		Console:        true,
		MaxBytes:       cfg.Logging.MaxBytes,
		BackupCount:    cfg.Logging.BackupCount,
		LokiEnabled:    cfg.Logging.LokiEnabled,
		LokiEndpoint:   cfg.Logging.LokiEndpoint,
		LokiAuthHeader: cfg.Logging.LokiAuthHeader,
		LokiBatchSize:  cfg.Logging.LokiBatchSize,
	})
	defer srvLog.Close()

	redisPassword := ""
	if cfg.Redis.Password != nil {
		redisPassword = *cfg.Redis.Password
	}
	redis, err := repository.NewRedisRepository(repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		Password:  redisPassword,
		KeyPrefix: cfg.Redis.KeyPrefix,
		TLS:       cfg.Redis.TLS,
	}, srvLog)
	if err != nil {
		srvLog.Warn().Err(err).Msg("Redis connection failed")
	}

	// Create exchange registry for multi-exchange support
	registry := routes.NewExchangeRegistry()

	// Register CoinDCX exchange
	if os.Getenv("COINDCX_API_KEY") != "" {
		coindcxAPI, err := exchange.NewExchangeAPI(
			"coindcx",
			"https://api.coindcx.com",
			os.Getenv("COINDCX_API_KEY"),
			os.Getenv("COINDCX_API_SECRET"),
			srvLog,
			true,
		)
		if err != nil {
			srvLog.Error().Err(err).Msg("Failed to create CoinDCX API")
		} else {
			registry.Register("coindcx", coindcxAPI, cfg.Market.Symbols)
			srvLog.Info().Str("exchange", "coindcx").Msg("✓ Exchange registered")
		}
	} else {
		srvLog.Warn().Str("exchange", "coindcx").Msg("⚠ CoinDCX API credentials not found")
	}

	// Load documentation
	docsLoader := handlers.NewDocsLoader(*docsDir, *rootDir)
	if err := docsLoader.Load(); err != nil {
		srvLog.Warn().Err(err).Msg("Failed to load docs")
	}
	srvLog.Info().Int("pages", len(docsLoader.Pages)).Msg("📄 Documentation loaded")

	// Create Gin router
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()

	// Add middleware
	router.Use(recoveryMiddleware())
	router.Use(loggingMiddleware())
	router.Use(tracingMiddleware())

	// Create controllers with Binance rate limit from config
	controllers := routes.NewControllersWithConfig(registry, redis, binanceRateLimit)
	controllers.SetProfileConfig(profileConfig)

	// Register routes
	registerPageRoutes(router, docsLoader, staticFiles, tradingProfile)
	routes.RegisterAPIRoutes(router, controllers)

	// Initialize and start footprint WebSocket handler
	footprintWS := ws.NewFootprintHandler()
	if err := footprintWS.Start(); err != nil {
		srvLog.Error().Err(err).Msg("Failed to start footprint WebSocket handler")
	} else {
		// Register WebSocket route for footprint data
		router.GET("/ws/footprint", footprintWS.HandleWebSocket)
		srvLog.Info().Msg("🔌 Footprint WebSocket endpoint registered at /ws/footprint")
	}

	// Initialize and start kline WebSocket handler for real-time candlestick data
	klineWS := ws.NewKlineHandler()
	if err := klineWS.Start(); err != nil {
		srvLog.Error().Err(err).Msg("Failed to start kline WebSocket handler")
	} else {
		router.GET("/ws/kline", klineWS.HandleWebSocket)
		srvLog.Info().Msg("🔌 Kline WebSocket endpoint registered at /ws/kline")
	}

	// Swagger documentation endpoint
	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	// Add profile endpoint
	router.GET("/api/profile", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"profile":        tradingProfile,
			"valid_profiles": []string{"scalping", "intraday", "swing"},
		})
	})

	// pprof endpoints
	pprofGroup := router.Group("/debug/pprof")
	{
		pprofGroup.GET("/", gin.WrapF(pprof.Index))
		pprofGroup.GET("/cmdline", gin.WrapF(pprof.Cmdline))
		pprofGroup.GET("/profile", gin.WrapF(pprof.Profile))
		pprofGroup.GET("/symbol", gin.WrapF(pprof.Symbol))
		pprofGroup.POST("/symbol", gin.WrapF(pprof.Symbol))
		pprofGroup.GET("/trace", gin.WrapF(pprof.Trace))
		pprofGroup.GET("/allocs", gin.WrapH(pprof.Handler("allocs")))
		pprofGroup.GET("/block", gin.WrapH(pprof.Handler("block")))
		pprofGroup.GET("/goroutine", gin.WrapH(pprof.Handler("goroutine")))
		pprofGroup.GET("/heap", gin.WrapH(pprof.Handler("heap")))
		pprofGroup.GET("/mutex", gin.WrapH(pprof.Handler("mutex")))
		pprofGroup.GET("/threadcreate", gin.WrapH(pprof.Handler("threadcreate")))
	}

	addr := fmt.Sprintf(":%d", *port)
	srvLog.Info().Str("addr", addr).Msg("📚 Web server starting")

	// Create server with graceful shutdown
	server := &http.Server{
		Addr:    addr,
		Handler: router,
	}

	// Handle shutdown signals
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		sig := <-sigChan

		srvLog.Info().Str("signal", sig.String()).Msg("Received shutdown signal")

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		// Stop WebSocket handlers
		footprintWS.Stop()
		klineWS.Stop()

		if tp != nil {
			_ = tp.Shutdown(ctx)
		}
		_ = server.Shutdown(ctx)
	}()

	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		srvLog.Fatal().Err(err).Msg("Server failed")
	}
}

func recoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				srvLog.Error().Interface("error", err).Str("path", c.Request.URL.Path).Msg("Panic recovered")
				c.AbortWithStatus(http.StatusInternalServerError)
			}
		}()
		c.Next()
	}
}

func loggingMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Skip logging for static assets
		if strings.HasPrefix(c.Request.URL.Path, "/static/") {
			c.Next()
			return
		}

		start := time.Now()
		c.Next()
		duration := time.Since(start)

		// Format duration with unit for clarity
		var durationStr string
		if duration < time.Millisecond {
			durationStr = fmt.Sprintf("%.2fµs", float64(duration.Microseconds()))
		} else if duration < time.Second {
			durationStr = fmt.Sprintf("%.2fms", float64(duration.Microseconds())/1000)
		} else {
			durationStr = fmt.Sprintf("%.2fs", duration.Seconds())
		}

		srvLog.Info().
			Str("method", c.Request.Method).
			Str("path", c.Request.URL.Path).
			Int("status", c.Writer.Status()).
			Str("duration", durationStr).
			Msg("HTTP request")
	}
}

func tracingMiddleware() gin.HandlerFunc {
	tracer := otel.Tracer(models.ServiceWebServer)
	return func(c *gin.Context) {
		// Skip tracing for static assets
		if strings.HasPrefix(c.Request.URL.Path, "/static/") {
			c.Next()
			return
		}

		ctx, span := tracer.Start(c.Request.Context(), c.Request.Method+" "+c.Request.URL.Path,
			trace.WithAttributes(
				attribute.String("http.method", c.Request.Method),
				attribute.String("http.url", c.Request.URL.String()),
				attribute.String("http.path", c.Request.URL.Path),
				attribute.String("http.user_agent", c.Request.UserAgent()),
			),
		)
		defer span.End()

		c.Request = c.Request.WithContext(ctx)
		c.Next()

		span.SetAttributes(attribute.Int("http.status_code", c.Writer.Status()))
	}
}

func loadEnv() {
	if err := godotenv.Load(); err != nil {
		if err := godotenv.Load("../.env"); err != nil {
			fmt.Println("Warning: .env file not found, using environment variables")
		}
	}
}

func registerPageRoutes(router *gin.Engine, docs *handlers.DocsLoader, staticFS embed.FS, tradingProfile string) {
	// Serve static files
	staticSubFS, _ := fs.Sub(staticFS, "static")
	router.StaticFS("/static", http.FS(staticSubFS))

	// Page routes
	router.GET("/", func(c *gin.Context) {
		if _, ok := docs.Pages["readme"]; ok {
			c.Redirect(http.StatusFound, "/doc/readme")
			return
		}
		if _, ok := docs.Pages["overview"]; ok {
			c.Redirect(http.StatusFound, "/doc/overview")
			return
		}
		if len(docs.Navigation) > 0 && len(docs.Navigation[0].Items) > 0 {
			c.Redirect(http.StatusFound, "/doc/"+docs.Navigation[0].Items[0].Slug)
			return
		}
		c.String(http.StatusNotFound, "No documentation found")
	})

	router.GET("/account", servePage(staticFS, "account.html"))
	router.GET("/chart", servePage(staticFS, "chart.html"))
	router.GET("/liquidation", servePage(staticFS, "liquidation.html"))
	router.GET("/trades", servePage(staticFS, "trades.html"))

	// Documentation routes
	router.GET("/doc/:slug", func(c *gin.Context) {
		slug := c.Param("slug")
		page, ok := docs.Pages[slug]
		if !ok {
			c.String(http.StatusNotFound, "Page not found")
			return
		}

		data := handlers.PageData{
			Title:      page.Title,
			Content:    page.Content,
			Navigation: docs.Navigation,
			CurrentDoc: slug,
		}

		c.Header("Content-Type", "text/html; charset=utf-8")
		if err := handlers.DocsTemplate.Execute(c.Writer, data); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
		}
	})

	// Search endpoint
	router.GET("/api/search", func(c *gin.Context) {
		query := strings.ToLower(c.Query("q"))
		if query == "" {
			c.JSON(http.StatusOK, []interface{}{})
			return
		}
		results := docs.Search(query)
		c.JSON(http.StatusOK, results)
	})
}

func servePage(staticFS embed.FS, filename string) gin.HandlerFunc {
	return func(c *gin.Context) {
		content, err := staticFS.ReadFile("static/pages/" + filename)
		if err != nil {
			c.String(http.StatusNotFound, "Page not found")
			return
		}
		c.Header("Content-Type", "text/html; charset=utf-8")
		_, _ = c.Writer.Write(content)
	}
}

// buildProfileConfig creates a ProfileConfig from loaded service configs.
func buildProfileConfig(profile string, vpCfg, watchCfg, execCfg *config.Config) *market.ProfileConfig {
	pc := &market.ProfileConfig{
		Profile: profile,
	}

	if vpCfg != nil {
		pc.DirectionTimeframe = vpCfg.Redis.AnalysisTimeframe
		pc.DirectionMaxCandles = vpCfg.Redis.MaxCandles
		pc.LiquidationTimeframe = vpCfg.Redis.AnalysisTimeframe
		pc.LiquidationMaxCandles = vpCfg.Redis.MaxCandles
	}

	if watchCfg != nil {
		pc.CHOCHTimeframe = watchCfg.Strategy.StrategyExecution.CHOCHTimeframe
		pc.CHOCHMaxAgeCandles = watchCfg.Strategy.StrategyExecution.CHOCHMaxAgeCandles
		pc.ExecutionTimeframe = watchCfg.Strategy.StrategyExecution.ExecutionTimeframe
	}

	if execCfg != nil {
		pc.LTFTimeframe = execCfg.Strategy.Watcher.LTFTimeframe
		pc.LTFCandles = execCfg.Strategy.Watcher.LTFCandles
	}

	return pc
}
