// Package multiexchange provides utilities for running services across multiple exchanges.
package multiexchange

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/interfaces"
)

// ServiceFactory is a function that creates a service for a given exchange.
type ServiceFactory func(
	ctx context.Context,
	exchangeAPI interfaces.ExchangeAPI,
	exchangeName string,
	symbols []string,
	cfg *config.Config,
) (Runnable, error)

// Runnable represents a service that can be run.
// The intervalSeconds parameter allows configuring the run interval (0 uses default).
type Runnable interface {
	Run(ctx context.Context, intervalSeconds int) error
}

// SimpleRunnable represents a service with a simpler Run signature.
type SimpleRunnable interface {
	Run(ctx context.Context) error
}

// RunnableWrapper wraps a SimpleRunnable to implement Runnable.
type RunnableWrapper struct {
	service SimpleRunnable
}

// Run implements Runnable by ignoring the intervalSeconds parameter.
func (w *RunnableWrapper) Run(ctx context.Context, intervalSeconds int) error {
	return w.service.Run(ctx)
}

// WrapSimpleRunnable wraps a SimpleRunnable to implement Runnable.
func WrapSimpleRunnable(s SimpleRunnable) Runnable {
	return &RunnableWrapper{service: s}
}

// Runner manages running services across multiple exchanges in parallel.
type Runner struct {
	registry *exchange.ExchangeRegistry
	cfg      *config.Config
	services map[string][]Runnable // exchange name -> services
	mu       sync.RWMutex
}

// NewRunner creates a new multi-exchange runner.
func NewRunner(registry *exchange.ExchangeRegistry, cfg *config.Config) *Runner {
	return &Runner{
		registry: registry,
		cfg:      cfg,
		services: make(map[string][]Runnable),
	}
}

// RegisterService registers a service factory to be run for each exchange.
// The factory will be called once per exchange to create exchange-specific service instances.
func (r *Runner) RegisterService(name string, factory ServiceFactory) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, instance := range r.registry.GetAll() {
		ctx := context.Background()
		service, err := factory(ctx, instance.API, instance.Name, instance.Symbols, r.cfg)
		if err != nil {
			return fmt.Errorf("failed to create %s service for exchange %s: %w",
				name, instance.Name, err)
		}

		r.services[instance.Name] = append(r.services[instance.Name], service)
		log.Printf("[MultiExchange] Registered %s service for exchange: %s", name, instance.Name)
	}

	return nil
}

// Run starts all registered services for all exchanges in parallel.
// It blocks until the context is cancelled or all services complete.
// Uses intervalSeconds=0 to let each service use its default interval.
func (r *Runner) Run(ctx context.Context) error {
	return r.RunWithInterval(ctx, 0)
}

// RunWithInterval starts all registered services with a specific interval.
func (r *Runner) RunWithInterval(ctx context.Context, intervalSeconds int) error {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var wg sync.WaitGroup
	errChan := make(chan error, len(r.services)*10) // Buffer for potential errors

	for exchangeName, services := range r.services {
		for _, service := range services {
			wg.Add(1)
			go func(exName string, svc Runnable) {
				defer wg.Done()
				log.Printf("[MultiExchange] Starting service for exchange: %s", exName)
				if err := svc.Run(ctx, intervalSeconds); err != nil {
					if ctx.Err() == nil { // Only report if not cancelled
						errChan <- fmt.Errorf("service error on %s: %w", exName, err)
					}
				}
				log.Printf("[MultiExchange] Service stopped for exchange: %s", exName)
			}(exchangeName, service)
		}
	}

	// Wait for all services to complete
	wg.Wait()
	close(errChan)

	// Collect any errors
	var errs []error
	for err := range errChan {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return fmt.Errorf("multiple service errors: %v", errs)
	}

	return nil
}

// RunForExchange runs all services for a specific exchange.
func (r *Runner) RunForExchange(ctx context.Context, exchangeName string) error {
	return r.RunForExchangeWithInterval(ctx, exchangeName, 0)
}

// RunForExchangeWithInterval runs all services for a specific exchange with a specific interval.
func (r *Runner) RunForExchangeWithInterval(ctx context.Context, exchangeName string, intervalSeconds int) error {
	r.mu.RLock()
	services, ok := r.services[exchangeName]
	r.mu.RUnlock()

	if !ok {
		return fmt.Errorf("no services registered for exchange: %s", exchangeName)
	}

	var wg sync.WaitGroup
	errChan := make(chan error, len(services))

	for _, service := range services {
		wg.Add(1)
		go func(svc Runnable) {
			defer wg.Done()
			if err := svc.Run(ctx, intervalSeconds); err != nil {
				if ctx.Err() == nil {
					errChan <- err
				}
			}
		}(service)
	}

	wg.Wait()
	close(errChan)

	var errs []error
	for err := range errChan {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return fmt.Errorf("service errors: %v", errs)
	}

	return nil
}

// GetExchangeCount returns the number of registered exchanges.
func (r *Runner) GetExchangeCount() int {
	return r.registry.Count()
}

// GetExchangeNames returns the names of all registered exchanges.
func (r *Runner) GetExchangeNames() []string {
	return r.registry.Names()
}

// ExchangeServiceGroup groups services by exchange for coordinated execution.
type ExchangeServiceGroup struct {
	ExchangeName string
	ExchangeAPI  interfaces.ExchangeAPI
	Symbols      []string
	Services     []Runnable
}

// GetServiceGroups returns all services grouped by exchange.
func (r *Runner) GetServiceGroups() []*ExchangeServiceGroup {
	r.mu.RLock()
	defer r.mu.RUnlock()

	groups := make([]*ExchangeServiceGroup, 0, len(r.services))
	for _, instance := range r.registry.GetAll() {
		groups = append(groups, &ExchangeServiceGroup{
			ExchangeName: instance.Name,
			ExchangeAPI:  instance.API,
			Symbols:      instance.Symbols,
			Services:     r.services[instance.Name],
		})
	}
	return groups
}
