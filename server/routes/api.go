package routes

import (
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/handlers/account"
	"github.com/asifr/quant-trading/server/handlers/market"
	"github.com/asifr/quant-trading/server/handlers/trades"
)

// ExchangeInstance holds an exchange API and its metadata.
type ExchangeInstance struct {
	Name    string
	API     interfaces.ExchangeAPI
	Symbols []string
}

// ExchangeRegistry manages multiple exchange instances.
type ExchangeRegistry struct {
	exchanges map[string]*ExchangeInstance
	mu        sync.RWMutex
	defaultEx string
}

// NewExchangeRegistry creates a new exchange registry.
func NewExchangeRegistry() *ExchangeRegistry {
	return &ExchangeRegistry{
		exchanges: make(map[string]*ExchangeInstance),
	}
}

// Register adds an exchange to the registry.
func (r *ExchangeRegistry) Register(name string, api interfaces.ExchangeAPI, symbols []string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	name = strings.ToLower(name)
	r.exchanges[name] = &ExchangeInstance{
		Name:    name,
		API:     api,
		Symbols: symbols,
	}

	if r.defaultEx == "" {
		r.defaultEx = name
	}
}

// Get returns an exchange by name, or the default if name is empty.
func (r *ExchangeRegistry) Get(name string) *ExchangeInstance {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if name == "" {
		name = r.defaultEx
	}
	name = strings.ToLower(name)
	return r.exchanges[name]
}

// GetDefault returns the default exchange.
func (r *ExchangeRegistry) GetDefault() *ExchangeInstance {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.exchanges[r.defaultEx]
}

// Names returns all registered exchange names.
func (r *ExchangeRegistry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.exchanges))
	for name := range r.exchanges {
		names = append(names, name)
	}
	return names
}

// Controllers holds all API controllers with exchange selection support.
type Controllers struct {
	Registry         *ExchangeRegistry
	redis            *repository.RedisRepository
	profileConfig    *market.ProfileConfig
	binanceRateLimit float64 // Binance API rate limit (requests per second)

	marketControllers  map[string]*market.Controller
	tradesControllers  map[string]*trades.Controller
	accountControllers map[string]*account.Controller
	mu                 sync.RWMutex
}

// NewControllers creates controllers with exchange registry support.
func NewControllers(registry *ExchangeRegistry, redis *repository.RedisRepository) *Controllers {
	return &Controllers{
		Registry:           registry,
		redis:              redis,
		binanceRateLimit:   7, // Default 7 req/s
		marketControllers:  make(map[string]*market.Controller),
		tradesControllers:  make(map[string]*trades.Controller),
		accountControllers: make(map[string]*account.Controller),
	}
}

// NewControllersWithConfig creates controllers with exchange registry and config support.
func NewControllersWithConfig(registry *ExchangeRegistry, redis *repository.RedisRepository, binanceRateLimit float64) *Controllers {
	if binanceRateLimit <= 0 {
		binanceRateLimit = 7
	}
	return &Controllers{
		Registry:           registry,
		redis:              redis,
		binanceRateLimit:   binanceRateLimit,
		marketControllers:  make(map[string]*market.Controller),
		tradesControllers:  make(map[string]*trades.Controller),
		accountControllers: make(map[string]*account.Controller),
	}
}

// SetProfileConfig sets the profile configuration for all market controllers.
func (c *Controllers) SetProfileConfig(cfg *market.ProfileConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.profileConfig = cfg
	for _, ctrl := range c.marketControllers {
		ctrl.SetProfileConfig(cfg)
	}
}

func (c *Controllers) getMarketController(exchangeName string) *market.Controller {
	c.mu.RLock()
	if ctrl, ok := c.marketControllers[exchangeName]; ok {
		c.mu.RUnlock()
		return ctrl
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if ctrl, ok := c.marketControllers[exchangeName]; ok {
		return ctrl
	}

	ex := c.Registry.Get(exchangeName)
	if ex == nil {
		return nil
	}

	ctrl := market.NewControllerWithRateLimit(ex.API, c.redis, ex.Symbols, ex.Name, c.binanceRateLimit)
	if c.profileConfig != nil {
		ctrl.SetProfileConfig(c.profileConfig)
	}
	c.marketControllers[exchangeName] = ctrl
	return ctrl
}

func (c *Controllers) getTradesController(exchangeName string) *trades.Controller {
	c.mu.RLock()
	if ctrl, ok := c.tradesControllers[exchangeName]; ok {
		c.mu.RUnlock()
		return ctrl
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if ctrl, ok := c.tradesControllers[exchangeName]; ok {
		return ctrl
	}

	ex := c.Registry.Get(exchangeName)
	if ex == nil {
		return nil
	}

	ctrl := trades.NewController(ex.API, c.redis, ex.Name)
	c.tradesControllers[exchangeName] = ctrl
	return ctrl
}

func (c *Controllers) getAccountController(exchangeName string) *account.Controller {
	c.mu.RLock()
	if ctrl, ok := c.accountControllers[exchangeName]; ok {
		c.mu.RUnlock()
		return ctrl
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	if ctrl, ok := c.accountControllers[exchangeName]; ok {
		return ctrl
	}

	ex := c.Registry.Get(exchangeName)
	if ex == nil {
		return nil
	}

	ctrl := account.NewController(ex.API)
	c.accountControllers[exchangeName] = ctrl
	return ctrl
}

func (c *Controllers) extractExchange(ctx *gin.Context) string {
	exchange := ctx.Query("exchange")
	if exchange == "" {
		if def := c.Registry.GetDefault(); def != nil {
			return def.Name
		}
	}
	return strings.ToLower(exchange)
}

// Middleware to inject exchange controller
func (c *Controllers) withMarketController(handler func(*gin.Context, *market.Controller)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		exchangeName := c.extractExchange(ctx)
		ctrl := c.getMarketController(exchangeName)
		if ctrl == nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "Exchange not found: " + exchangeName})
			return
		}
		handler(ctx, ctrl)
	}
}

func (c *Controllers) withTradesController(handler func(*gin.Context, *trades.Controller)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		exchangeName := c.extractExchange(ctx)
		ctrl := c.getTradesController(exchangeName)
		if ctrl == nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "Exchange not found: " + exchangeName})
			return
		}
		handler(ctx, ctrl)
	}
}

func (c *Controllers) withAccountController(handler func(*gin.Context, *account.Controller)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		exchangeName := c.extractExchange(ctx)
		ctrl := c.getAccountController(exchangeName)
		if ctrl == nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "Exchange not found: " + exchangeName})
			return
		}
		handler(ctx, ctrl)
	}
}

// RegisterAPIRoutes registers all API routes with Gin router.
// @title Quant Trading API
func RegisterAPIRoutes(router *gin.Engine, c *Controllers) {
	api := router.Group("/api")
	{
		// GetExchanges returns list of registered exchanges
		// @Summary Get registered exchanges
		// @Description Returns list of registered exchanges and the default exchange
		// @Tags Config
		// @Accept json
		// @Produce json
		// @Success 200 {object} map[string]interface{}
		// @Router /exchanges [get]
		api.GET("/exchanges", func(ctx *gin.Context) {
			names := c.Registry.Names()
			defaultEx := ""
			if def := c.Registry.GetDefault(); def != nil {
				defaultEx = def.Name
			}
			ctx.JSON(http.StatusOK, gin.H{
				"exchanges": names,
				"default":   defaultEx,
			})
		})

		// Chart endpoints
		chart := api.Group("/chart")
		{
			chart.GET("/candles", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.Candles(ctx.Writer, ctx.Request)
			}))
			chart.GET("/liquidation", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.Liquidation(ctx.Writer, ctx.Request)
			}))
			chart.GET("/positions", c.withAccountController(func(ctx *gin.Context, ctrl *account.Controller) {
				ctrl.Positions(ctx.Writer, ctx.Request)
			}))
			chart.GET("/watchlist", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.Watchlist(ctx.Writer, ctx.Request)
			}))
			chart.GET("/binance-footprint", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.BinanceFootprint(ctx.Writer, ctx.Request)
			}))
			chart.GET("/cvd", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.CVDData(ctx.Writer, ctx.Request)
			}))
			chart.GET("/volume-profile", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.VolumeProfile(ctx.Writer, ctx.Request)
			}))
			chart.GET("/volume-profiles", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.VolumeProfiles(ctx.Writer, ctx.Request)
			}))
			chart.GET("/structure-vp", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.StructureVP(ctx.Writer, ctx.Request)
			}))
		}

		// Volume Profile endpoints
		api.GET("/volumeprofile/all", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
			ctrl.AllVolumeProfiles(ctx.Writer, ctx.Request)
		}))

		// Account endpoints
		accountGroup := api.Group("/account")
		{
			accountGroup.GET("/balance", c.withAccountController(func(ctx *gin.Context, ctrl *account.Controller) {
				ctrl.Balance(ctx.Writer, ctx.Request)
			}))
		}

		// Market data endpoints
		api.GET("/ticker", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
			ctrl.Ticker(ctx.Writer, ctx.Request)
		}))

		marketGroup := api.Group("/market")
		{
			marketGroup.GET("/precision", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.MarketPrecision(ctx.Writer, ctx.Request)
			}))
		}

		// Config endpoints
		configGroup := api.Group("/config")
		{
			configGroup.GET("/symbols", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.Symbols(ctx.Writer, ctx.Request)
			}))
			configGroup.GET("/chart", c.withMarketController(func(ctx *gin.Context, ctrl *market.Controller) {
				ctrl.ChartConfig(ctx.Writer, ctx.Request)
			}))
		}

		// Trade endpoints
		api.GET("/trades", c.withTradesController(func(ctx *gin.Context, ctrl *trades.Controller) {
			ctrl.ActiveTrades(ctx.Writer, ctx.Request)
		}))
		api.GET("/trades/history", c.withTradesController(func(ctx *gin.Context, ctrl *trades.Controller) {
			ctrl.TradeHistory(ctx.Writer, ctx.Request)
		}))
	}
}
