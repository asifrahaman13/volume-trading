# Contributing to Quant Trading

This guide explains how to set up your environment, run the Go services, and run the Go "scripts" (CLI tools under `cmd/`).

## Prerequisites

- **Go 1.21+**
- **Redis** (required for service communication and trade data persistence)
- **CoinDCX API credentials** in a `.env` file (required for live API calls)

## Repo layout (Go)

- `configs/shared.yaml`: shared config (redis, exchange base url, logging, market symbols, risk management, etc.)
- `configs/service_direction.yaml`: Direction Service overrides
- `configs/service_liquidation.yaml`: Liquidation Service overrides (zone types, liquidity targets)
- `configs/service_execution.yaml`: Execution Service overrides (CHOCH, FVG, risk management)
- `configs/service_order_manager.yaml`: Order Manager overrides (trailing SL)
- `cmd/service_direction`: Go Direction Service binary entry
- `cmd/service_liquidation`: Go Liquidation Service binary entry
- `cmd/service_execution`: Go Execution Service binary entry
- `cmd/service_order_manager`: Go Order Manager binary entry
- `cmd/*`: Go CLI tools (the "scripts")

### Config merging behavior

When you pass `--config configs/service_*.yaml`, the loader automatically deep-merges **`configs/shared.yaml` + that service file** (if `shared.yaml` exists next to it).

## Environment variables

Create a `.env` file (same keys as Python):

```bash
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret
```

Optional (if you use them in your config):

```bash
# If redis has password
REDIS_PASSWORD=...
```

Most commands accept:

- `--env /path/to/.env` (optional; default loader also tries common locations)
- `--config /path/to/config.yaml`

## Start dependencies

### Option 1: Docker (Recommended)

The easiest way to run all services is using Docker Compose:

```bash
# Start all services (Redis and all trading services)
docker compose up -d

# Or build and start
docker compose up -d --build

# View logs
docker compose logs -f

# Stop all services
docker compose down
```

See the [Docker Commands](#docker-commands) section below for more details.

### Option 2: Manual Setup

#### Redis

```bash
redis-cli ping
```

## Building

From `quant-trading/`:

```bash
go build ./...
```

To build binaries:

```bash
mkdir -p bin
go build -o bin/service_direction ./cmd/service_direction
go build -o bin/service_liquidation ./cmd/service_liquidation
go build -o bin/service_execution ./cmd/service_execution
```

## Makefile Commands (Recommended)

**🚀 For faster development, use the included Makefile instead of typing long commands!**

### Quick Start Commands

The most commonly used commands for development:

```bash
# Start services
make direction      # Direction Service (market direction analysis)
make liquidation    # Liquidation Service (liquidation zone detection)
make execution      # Execution Service (trade execution)
make order-manager  # Order Manager Service

# Quick shortcuts
make dir   # Direction Service
make liq   # Liquidation Service
make exec  # Execution Service
make om    # Order Manager

# Stop all running services
make stop

# Force kill if services are stuck
make kill

# See all available commands with descriptions
make help
```

### Individual Symbol Analysis Commands

For analyzing specific trading pairs:

```bash
# Complete analysis (direction + liquidation zones)
make analyze-symbol SYMBOL=BTCUSDT
make analyze-symbol SYMBOL=ALLOUSDT

# Direction analysis only
make direction-symbol SYMBOL=BTCUSDT

# Detailed validation with full logs
make validate-symbol-direction SYMBOL=BTCUSDT
make validate-symbol-liquidation SYMBOL=BTCUSDT
make validate-symbol-execution SYMBOL=BTCUSDT

# Show stop-loss and take-profit levels
make show-sl-tp SYMBOL=BTCUSDT DIRECTION=long
make show-sl-tp SYMBOL=ETHUSDT DIRECTION=short

# Quick shortcuts for popular symbols
make allousdt     # Complete analysis for ALLOUSDT
make btcusdt      # Complete analysis for BTCUSDT  
make ethusdt      # Complete analysis for ETHUSDT
make solusdt      # Complete analysis for SOLUSDT
```

### Development Commands

```bash
# Build all services
make build

# Run tests
make test
make test-verbose    # with detailed output

# Clean build artifacts
make clean

# Format code (runs go fmt ./...)
make fmt

# Run code quality checks
make vet
make lint           # if golangci-lint is installed

# Install/update dependencies
make deps

# Full setup (deps + build)
make install
```

### Testing & Validation Tools

```bash
# Test your CHOCH detection algorithm
make test-choch

# Test Point of Interest system  
make test-poi

# Validate the 3-step pipeline
make validate-direction     # Step 1: Direction analysis
make validate-liquidation   # Step 2: Liquidation zones
make validate-execution     # Step 3: Execution logic

# Run backtesting
make backtest

# Validate service configurations
make check-config
```

### Analysis & Monitoring Tools

```bash
# Monitor running services
make monitor

# Check market precision settings
make market-precision

# Show stop-loss and take-profit levels
make sl-tp-levels

# Get symbol direction analysis
make symbol-direction

# Run parity validation checks
make parity-check

# Insert sample trading signals for testing
make insert-signals
```

### Performance Profiling

The system includes built-in pprof support for CPU, memory, and goroutine profiling. All profiling is done via Go CLI tools.

**Service-specific profiling (30 second CPU profile):**

```bash
make profile-execution      # Execution service
make profile-watchlist      # Watchlist service
make profile-liquidation    # Liquidation service
make profile-direction      # Direction service
make profile-order-manager  # Order Manager service
make profile-server         # Web server
```

**View and analyze profiles:**

```bash
make pprof-view FILE=profiles/execution_cpu.prof   # Open in browser
make pprof-top FILE=profiles/execution_cpu.prof    # Show top consumers
make profile-clean                                  # Clean all profiles
```

**Using Go CLI directly (more options):**

```bash
# Profile with custom options
go run ./cmd/cli/profile --service execution --type cpu --duration 60
go run ./cmd/cli/profile --service watchlist --type heap
go run ./cmd/cli/profile --service liquidation --type goroutine

# View profiles
go run ./cmd/cli/pprof-view profiles/execution_cpu.prof
go run ./cmd/cli/pprof-top --lines 20 profiles/execution_heap.prof
```

**pprof ports for each service:**

| Service | pprof Port |
|---------|------------|
| Web Server | 3000 |
| Execution | 6061 |
| Watchlist | 6062 |
| Liquidation | 6063 |
| Direction | 6064 |
| Order Manager | 6065 |

**Profile types available:**
- `cpu` - CPU profile (where time is spent)
- `heap` - Memory/heap profile (current allocations)
- `goroutine` - Goroutine profile (active goroutines)
- `allocs` - Allocation profile (all allocations)
- `block` - Block profile (blocking events)
- `mutex` - Mutex profile (lock contention)
- `trace` - Execution trace (detailed events)

See [Performance Profiling Guide](docs/guides/profiling.md) for detailed documentation.

### Process Management

```bash
# Check what services are running
make status

# View recent logs
make logs

# Stop all Go processes (gentle)
make stop

# Force kill all Go processes
make kill
```

### Quick Reference

| Command | Description | Equivalent Long Command |
|---------|-------------|------------------------|
| `make execution` | Start Execution Service (Trading) | `go run ./cmd/service_execution --config ./configs/service_execution.yaml` |
| `make direction` | Start Direction Service (Market Analysis) | `go run ./cmd/service_direction --config ./configs/service_direction.yaml` |
| `make liquidation` | Start Liquidation Service | `go run ./cmd/service_liquidation --config ./configs/service_liquidation.yaml` |
| `make order-manager` | Start Order Manager | `go run ./cmd/service_order_manager --config ./configs/service_order_manager.yaml` |
| `make build` | Build all services | Individual `go build` commands for each service |
| `make test` | Run all tests | `go test ./...` |
| `make help` | Show all commands | Lists all available Makefile targets |

### Examples for Common Workflows

**Starting development:**
```bash
# Start Execution Service for trading development
make execution

# In another terminal, monitor the service
make monitor
```

**Running tests:**
```bash
# Run all tests
make test

# Test specific components
make test-choch
make validate-direction
```

**Code quality before commit:**
```bash
# Format, vet, and test everything
make fmt && make vet && make test
```

**Troubleshooting:**
```bash
# Check what's running
make status

# Stop everything and restart
make stop
make execution
```

The Makefile is designed to make development much faster and reduce typing. All commands include helpful emojis and descriptions to make them easy to remember!

## Running the Go services

Run them in order (Direction → Liquidation → Execution), because Liquidation depends on Direction's Redis output, and Execution depends on Liquidation's Redis output.

### Direction Service

```bash
go run ./cmd/service_direction --config ./configs/service_direction.yaml
```

### Liquidation Service (POI zones)

```bash
go run ./cmd/service_liquidation --config ./configs/service_liquidation.yaml
```

### Execution Service

**Warning:** Execution Service can place orders if configured to do so.

```bash
go run ./cmd/service_execution --config ./configs/service_execution.yaml
```

Execution Service also supports:

```bash
go run ./cmd/service_execution --config ./configs/service_execution.yaml --interval 60
```

## Logs

By default logs go into:

- `logs/service_direction_direction.log`
- `logs/service_liquidation_liquidation.log`
- `logs/service_execution_execution.log`

## Go "scripts" (CLI tools under `cmd/`)

These commands are the Go equivalents of the Python `scripts/` folder.

### CLI Tools (`cmd/cli/`)

The `cmd/cli/` folder contains standalone CLI tools:

```bash
# Profiling tools
go run ./cmd/cli/profile --service execution --type cpu --duration 30
go run ./cmd/cli/pprof-view profiles/execution_cpu.prof
go run ./cmd/cli/pprof-top --lines 20 profiles/execution_cpu.prof

# Fetch market details
go run ./cmd/cli/fetch-markets
```

### Config inspection

```bash
go run ./cmd/check_service_config --config ./configs/shared.yaml
```

### Direction utility

```bash
go run ./cmd/get_symbol_direction --symbol BTCUSDT --config ./configs/service_direction.yaml
go run ./cmd/get_symbol_direction --symbol BTCUSDT --config ./configs/service_direction.yaml --no-redis
```

### Show SL/TP levels (no orders)

```bash
go run ./cmd/show_sl_tp_levels --symbol BTCUSDT --direction long --config ./configs/service_execution.yaml
```

### Monitor services (Redis keys/status)

```bash
go run ./cmd/monitor_services --config ./configs/shared.yaml
go run ./cmd/monitor_services --config ./configs/shared.yaml --continuous
go run ./cmd/monitor_services --config ./configs/shared.yaml --symbol BTCUSDT
```

### Validation tools (Step 1/2/3)

```bash
go run ./cmd/validate_step1_direction --symbol BTCUSDT --config ./configs/service_direction.yaml
go run ./cmd/validate_step2_liquidation --symbol BTCUSDT --config ./configs/service_liquidation.yaml
go run ./cmd/validate_step3_execution --config ./configs/service_execution.yaml
```

`validate_step3_execution` is a **safe validator**: it reads zones from Redis and checks patterns, but **does not place orders**.

### Test direction across symbols

```bash
go run ./cmd/test_direction_poi_system --config ./configs/service_direction.yaml --quick
```

### Market precision dump

Writes `markets_details.json` (useful for precision/rounding checks):

```bash
go run ./cmd/market_precision --config ./configs/shared.yaml --out markets_details.json
```

### Parity check (Python ↔ Go Redis payloads)

If you're running both Python services and Go services against the same Redis:

```bash
go run ./cmd/parity_check --config ./configs/shared.yaml
```

### Backtest-style scanner (safe)

This tool reuses Direction Service/B logic and checks if a pattern is detectable on recent candles. It **does not place orders**.

```bash
go run ./cmd/backtest_simple --config ./configs/service_execution.yaml --exec-tf 15m
```

## Code style / quality

### Code Formatting

Before committing code, always run the Go formatter to ensure consistent code style:

```bash
# Format all Go files in the project (recommended)
go fmt ./...

# Alternative: Use gofmt directly
gofmt -w .
```

### Check Formatting (Without Changing Files)

To see which files need formatting without modifying them:

```bash
gofmt -l .
```

### Quality Checks

Run these commands to ensure code quality (same as CI pipeline):

```bash
# Format code
go fmt ./...

# Check for potential issues
go vet ./...

# Run tests
go test ./...

# Verify build
go build ./...
```

### Pre-commit Checklist

Before pushing code, run:

```bash
# One-liner quality check
go fmt ./... && go vet ./... && go test ./... && go build ./...
```

### IDE Integration

Most Go IDEs can be configured to automatically run `go fmt` on file save. This is highly recommended to maintain consistent formatting.

## Troubleshooting

### "config not found"

Always run with an explicit config:

```bash
go run ./cmd/service_direction --config ./configs/service_direction.yaml
```

### "API credentials not found"

Make sure `.env` exists and has:

```bash
COINDCX_API_KEY=...
COINDCX_API_SECRET=...
```

### Redis data missing

Verify Redis is reachable and the key prefix matches your config:

```bash
redis-cli KEYS "quant:direction:*"
redis-cli KEYS "quant:liquidation:*"
redis-cli KEYS "quant:execution:*"
```

## Docker Commands

Docker Compose provides the easiest way to run all services. The project has two compose files:

- **`compose.yml`** - Production (optimized builds)
- **`compose.dev.yml`** - Development (hot-reload with Air)

All commands use the modern `docker compose` syntax (with space, not hyphen).

### Production

```bash
# Start all services
docker compose up -d

# Build and start (use after code changes)
docker compose up -d --build

# View logs
docker compose logs -f

# Stop all services
docker compose down

# Stop and remove volumes (clean slate)
docker compose down -v
```

### Development (Hot Reload)

Development mode uses Air for hot-reloading Go services. Source code is mounted so changes are reflected immediately.

```bash
# Start development environment
docker compose -f compose.dev.yml up -d

# Build and start
docker compose -f compose.dev.yml up -d --build

# View logs
docker compose -f compose.dev.yml logs -f

# Stop development services
docker compose -f compose.dev.yml down

# Stop and remove volumes
docker compose -f compose.dev.yml down -v
```

**Note:** Development uses different ports to avoid conflicts with local services:
- Redis: `6380` (instead of 6379)

### View Logs

```bash
# Production - all services
docker compose logs -f

# Production - specific service
docker compose logs -f direction
docker compose logs -f execution

# Development - all services
docker compose -f compose.dev.yml logs -f

# Development - specific service
docker compose -f compose.dev.yml logs -f direction
```

### Individual Services (Production)

Start only the services you need:

```bash
# Infrastructure only (Redis)
docker compose up -d redis

# Direction Service with dependencies
docker compose up -d redis direction

# Liquidation Service with dependencies
docker compose up -d redis liquidation

# Execution Service with dependencies
docker compose up -d redis execution

# Order Manager with dependencies
docker compose up -d redis order_manager

# All services
docker compose up -d redis direction liquidation execution order_manager
```

### Container Management

```bash
# Show running containers (production)
docker compose ps

# Show running containers (development)
docker compose -f compose.dev.yml ps

# Restart all services
docker compose restart

# Restart specific service
docker compose restart direction

# Open shell in container
docker compose exec direction sh
docker compose exec redis redis-cli

# Build images without starting
docker compose build

# Pull latest base images
docker compose pull

# Remove all containers and images (production)
docker compose down -v --rmi all

# Remove all containers and images (development)
docker compose -f compose.dev.yml down -v --rmi all
```

### Makefile Shortcuts

For convenience, the Makefile provides shortcuts:

```bash
# Production
make docker-up          # Start production services
make docker-up-build    # Build and start production
make docker-down        # Stop production services
make docker-down-v      # Stop and remove volumes
make docker-logs        # View production logs
make docker-ps          # Show production containers
make docker-build       # Build production images
make docker-clean       # Remove all production resources

# Development
make docker-dev         # Start development services
make docker-dev-build   # Build and start development
make docker-dev-down    # Stop development services
make docker-dev-down-v  # Stop and remove volumes
make docker-dev-logs    # View development logs
make docker-dev-ps      # Show development containers
make docker-dev-clean   # Remove all development resources

# Individual services (production)
make docker-direction   # Start Direction Service
make docker-liquidation # Start Liquidation Service
make docker-execution   # Start Execution Service
make docker-order-manager # Start Order Manager
make docker-infra       # Start Redis

# Utilities
make docker-shell SERVICE=direction  # Shell into container
make docker-logs-service SERVICE=direction  # Logs for specific service
```

### Environment Variables

Create a `.env` file in the project root:

```bash
# Required for CoinDCX
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret

# Optional: Add more exchanges
BINANCE_API_KEY=your_binance_key
BINANCE_API_SECRET=your_binance_secret
```

### Service Dependencies

The services have the following dependencies:

| Service | Depends On |
|---------|------------|
| direction | redis |
| liquidation | redis, direction (for data) |
| execution | redis, liquidation (for data) |
| order_manager | redis |

### Ports

| Service | Production | Development |
|---------|------------|-------------|
| Redis | 6379 | 6380 |
