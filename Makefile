# Go Scalping Trading System Makefile
# Makes development and running services much easier!
#
# TRADING_PROFILE: Set to 'scalping', 'intraday', or 'swing' to use profile-specific configs
# Example: TRADING_PROFILE=scalping make volumeprofile

.PHONY: help build test clean run-* stop kill logs server telegram-test

# Export TRADING_PROFILE if set
ifdef TRADING_PROFILE
export TRADING_PROFILE
endif

# Default target
help: ## Show this help message
	@echo "🚀 Go Scalping Trading System"
	@echo ""
	@echo "Trading Profile: $${TRADING_PROFILE:-default (configs/)}"
	@echo "  Set TRADING_PROFILE=scalping|intraday|swing to use profile configs"
	@echo ""
	@echo "Available commands:"
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*##/ { printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

# ============================================================================
# 🏃 MAIN SERVICES (Most commonly used)
# ============================================================================

volumeprofile: ## 📈 Run Volume Profile Service (zone identification via volume analysis)
	@echo "📈 Starting Volume Profile Service..."
	go run ./cmd/service_volumeprofile --config ./configs/service_volumeprofile.yaml

watchlist: ## 📋 Run Watchlist Service (pattern detection, publishes to Redis)
	@echo "📋 Starting Watchlist Service..."
	go run ./cmd/service_watchlist --config ./configs/service_watchlist.yaml

orderflow: ## 📊 Run Orderflow Service (monitors orderflow patterns via WebSocket)
	@echo "📊 Starting Orderflow Service..."
	go run ./cmd/service_orderflow --config ./configs/service_orderflow.yaml

execution: ## 🚀 Run Execution Service (real-time pub/sub, ultra-low latency)
	@echo "🚀 Starting Execution Service..."
	go run ./cmd/service_execution --config ./configs/service_execution.yaml

order-manager: ## 📋 Run Order Manager Service (order management)
	@echo "📋 Starting Order Manager Service..."
	go run ./cmd/service_order_manager --config ./configs/service_order_manager.yaml

# ============================================================================
# 🛠️ DEVELOPMENT TOOLS
# ============================================================================

build: ## 🔨 Build all services
	@echo "🔨 Building all services..."
	@for service in service_watchlist service_execution service_order_manager service_volumeprofile; do \
		echo "Building $$service..."; \
		go build -o bin/$$service ./cmd/$$service; \
	done
	@echo "✅ All services built successfully!"

server: ## 🌐 Run web server (http://localhost:3000)
	@echo "🌐 Starting Web Server..."
	go run ./server -port 3000

test: ## 🧪 Run all tests
	@echo "🧪 Running tests..."
	@go test ./tests/... -v -count=1 2>&1 | tee /tmp/test_output.txt | grep -E "^(ok|FAIL|---|\?)" 
	@echo ""
	@echo "========================================"
	@echo "           TEST SUMMARY"
	@echo "========================================"
	@PASSED=$$(grep -c "^--- PASS" /tmp/test_output.txt 2>/dev/null || echo 0); \
	FAILED=$$(grep -c "^--- FAIL" /tmp/test_output.txt 2>/dev/null); \
	if [ -z "$$FAILED" ]; then FAILED=0; fi; \
	echo "✅ Passed: $$PASSED"; \
	echo "❌ Failed: $$FAILED"; \
	echo "========================================"

test-verbose: ## 🧪 Run tests with verbose output
	@echo "🧪 Running tests (verbose)..."
	@go test ./tests/... -v -count=1 2>&1 | tee /tmp/test_output.txt
	@echo ""
	@echo "========================================"
	@echo "           TEST SUMMARY"
	@echo "========================================"
	@PASSED=$$(grep -c "^--- PASS" /tmp/test_output.txt 2>/dev/null || echo 0); \
	FAILED=$$(grep -c "^--- FAIL" /tmp/test_output.txt 2>/dev/null); \
	if [ -z "$$FAILED" ]; then FAILED=0; fi; \
	echo "✅ Passed: $$PASSED"; \
	echo "❌ Failed: $$FAILED"; \
	echo "========================================"

clean: ## 🧹 Clean build artifacts
	@echo "🧹 Cleaning build artifacts..."
	rm -rf bin/
	rm -f service_* backtest test_* 2>/dev/null || true
	go clean

# ============================================================================
# 📊 PROFILING & PERFORMANCE (Go CLI)
# ============================================================================

# Service-specific profiling (uses Go CLI)
profile-execution: ## 📊 Profile Execution Service (CPU 30s)
	@go run ./cmd/cli/profile --service execution --type cpu --duration 30

profile-watchlist: ## 📊 Profile Watchlist Service (CPU 30s)
	@go run ./cmd/cli/profile --service watchlist --type cpu --duration 30

profile-volumeprofile: ## 📊 Profile Volume Profile Service (CPU 30s)
	@go run ./cmd/cli/profile --service volumeprofile --type cpu --duration 30

profile-order-manager: ## 📊 Profile Order Manager Service (CPU 30s)
	@go run ./cmd/cli/profile --service order-manager --type cpu --duration 30

profile-server: ## 📊 Profile Web Server (CPU 30s)
	@go run ./cmd/cli/profile --service server --type cpu --duration 30

# Generic profiling commands
profile: ## 📊 Profile a service (SERVICE=execution TYPE=cpu DURATION=30)
	@go run ./cmd/cli/profile --service $(SERVICE) --type $(TYPE) --duration $(DURATION)

profile-heap: ## 📊 Collect heap profile (SERVICE=execution)
	@go run ./cmd/cli/profile --service $(SERVICE) --type heap

pprof-view: ## 📊 View profile in browser (FILE=profiles/xxx.prof)
	@go run ./cmd/cli/pprof-view $(FILE)

pprof-top: ## 📊 Show top from profile (FILE=profiles/xxx.prof)
	@go run ./cmd/cli/pprof-top $(FILE)

telegram-test: ## 📱 Test Telegram notification (SYMBOL=BTCUSDT)
	@echo "📱 Testing Telegram integration..."
	@go run ./cmd/cli/telegram-test --symbol $(or $(SYMBOL),BTCUSDT)

profile-clean: ## 🧹 Clean profile files
	@echo "🧹 Cleaning profile files..."
	@rm -rf profiles/
	@echo "✅ Profiles cleaned"

# ============================================================================
# 🔧 UTILITIES & TOOLS
# ============================================================================

check-config: ## ⚙️ Validate service configurations
	@echo "⚙️ Checking service configurations..."
	go run ./cmd/check_service_config

monitor: ## 📺 Monitor running services (Use system tools)
	@echo "💡 Use system monitoring tools instead:"
	@echo "   ps aux | grep 'go run.*service_'"
	@echo "   make status"

# ============================================================================
# 🧪 TESTING & VALIDATION TOOLS
# ============================================================================

backtest: ## 📊 Run simple backtesting
	@echo "📊 Running backtest..."
	go run ./cmd/backtest_simple

test-tpsl-list: ## 📋 List open positions for TP/SL testing
	@echo "📋 Listing open positions..."
	go run ./cmd/test_tpsl --list

test-tpsl: ## 🎯 Test TP/SL API (POSITION_ID=xxx TP=price SL=price)
	@if [ -z "$(POSITION_ID)" ]; then \
		echo "❌ Error: Please specify POSITION_ID. Example: make test-tpsl POSITION_ID=xxx TP=100 SL=90"; \
		echo "   Use 'make test-tpsl-list' to see open positions"; \
		exit 1; \
	fi
	@echo "🎯 Setting TP/SL for position $(POSITION_ID)..."
	go run ./cmd/test_tpsl --position-id=$(POSITION_ID) --tp=$(TP) --sl=$(SL)

validate-execution: ## ✅ Validate Step 3: Execution logic
	@echo "✅ Validating execution logic..."
	go run ./cmd/validate_step3_execution

# ============================================================================
# 🎯 INDIVIDUAL SYMBOL ANALYSIS (Pass SYMBOL=XXXUSDT)
# ============================================================================

analyze-symbol: ## 🔍 Complete analysis for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make analyze-symbol SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🎯 Complete analysis for $(SYMBOL)..."
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	@echo "📈 Volume Profile Analysis"
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	@echo "Check Redis for volumeprofile:$(SYMBOL)"
	@echo ""
	@echo "✅ Analysis complete for $(SYMBOL)"

validate-symbol-execution: ## 🚀 Validate execution for single symbol (SYMBOL=BTCUSDT)
	@if [ -z "$(SYMBOL)" ]; then \
		echo "❌ Error: Please specify SYMBOL. Example: make validate-symbol-execution SYMBOL=BTCUSDT"; \
		exit 1; \
	fi
	@echo "🚀 Validating execution for $(SYMBOL)..."
	-@go run ./cmd/validate_step3_execution --symbol $(SYMBOL) --config ./configs/service_execution.yaml

show-sl-tp: ## 📏 Show SL/TP levels for symbol and direction (SYMBOL=BTCUSDT DIRECTION=long)
	@if [ -z "$(SYMBOL)" ] || [ -z "$(DIRECTION)" ]; then \
		echo "❌ Error: Please specify both SYMBOL and DIRECTION. Example: make show-sl-tp SYMBOL=BTCUSDT DIRECTION=long"; \
		exit 1; \
	fi
	@echo "📏 SL/TP levels for $(SYMBOL) $(DIRECTION)..."
	-@go run ./cmd/show_sl_tp_levels --symbol $(SYMBOL) --direction $(DIRECTION) --config ./configs/service_execution.yaml

# ============================================================================
# 📊 ANALYSIS TOOLS
# ============================================================================

sl-tp-levels: ## 📏 Show stop-loss and take-profit levels
	@echo "📏 Showing SL/TP levels..."
	go run ./cmd/show_sl_tp_levels

parity-check: ## ⚖️ Run parity validation checks
	@echo "⚖️ Running parity checks..."
	go run ./cmd/parity_check

# ============================================================================
# 🚦 PROCESS MANAGEMENT
# ============================================================================

stop: ## 🛑 Stop all running processes (gentle)
	@echo "🛑 Stopping all services..."
	@pkill -f "go run.*service_" || echo "No Go services running"

kill: ## ⚡ Force kill all processes
	@echo "⚡ Force killing all services..."
	@pkill -9 -f "go run.*service_" || echo "No Go services running"

stop-backend: ## 🛑 Stop only backend services
	@echo "🛑 Stopping backend services..."
	@pkill -f "go run.*service_" || echo "No Go services running"

logs: ## 📋 Show recent logs from terminal files
	@echo "📋 Recent service logs:"
	@ls -la ~/.cursor/projects/*/terminals/*.txt 2>/dev/null | tail -5 || echo "No terminal logs found"

# ============================================================================
# 🏗️ PROJECT SETUP
# ============================================================================

deps: ## 📦 Install/update dependencies
	@echo "📦 Installing dependencies..."
	go mod download
	go mod tidy

install: deps build ## 🚀 Full setup: install deps + build all

# ============================================================================
# 🔥 QUICK SHORTCUTS (Most used commands)
# ============================================================================

vp: volumeprofile ## 🔥 Quick shortcut for Volume Profile Service
wl: watchlist ## 🔥 Quick shortcut for Watchlist Service
exec: execution ## 🔥 Quick shortcut for Execution Service
om: order-manager ## 🔥 Quick shortcut for Order Manager

# Individual symbol analysis shortcuts
allousdt: ## 🎯 Quick analysis for ALLOUSDT
	@$(MAKE) analyze-symbol SYMBOL=ALLOUSDT

btcusdt: ## 🎯 Quick analysis for BTCUSDT
	@$(MAKE) analyze-symbol SYMBOL=BTCUSDT

ethusdt: ## 🎯 Quick analysis for ETHUSDT
	@$(MAKE) analyze-symbol SYMBOL=ETHUSDT

solusdt: ## 🎯 Quick analysis for SOLUSDT
	@$(MAKE) analyze-symbol SYMBOL=SOLUSDT

# ============================================================================
# 📖 DOCUMENTATION
# ============================================================================

docs-list: ## 📖 List available documentation files
	@echo "📖 Available documentation:"
	@find docs/ -name "*.md" 2>/dev/null | head -20 || echo "No docs/ directory found"

# ============================================================================
# 🎨 DEVELOPMENT HELPERS
# ============================================================================

fmt: ## 🎨 Format Go code
	@echo "🎨 Formatting Go code..."
	go fmt ./...

lint: ## 🔍 Run linter (if available)
	@echo "🔍 Running linter..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not installed. Run: go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest"; \
	fi

vet: ## 🔬 Run go vet
	@echo "🔬 Running go vet..."
	go vet ./...

# ============================================================================
# 📊 QUICK STATUS
# ============================================================================

status: ## 📊 Show running services status
	@echo "📊 Go Scalping Services Status:"
	@echo ""
	@echo "🔧 Backend Services:"
	@ps aux | grep "go run.*service_" | grep -v grep || echo "No backend services running"
	@echo ""
	@echo "📋 Recent terminal outputs:"
	@find ~/.cursor/projects -name "*.txt" -path "*/terminals/*" -newer ~/.cursor/projects -exec basename {} \; 2>/dev/null | head -3 || echo "No recent terminal outputs"

# ============================================================================
# 🐳 DOCKER COMMANDS (Production)
# ============================================================================

docker-up: ## 🐳 Start all services (production)
	@echo "🐳 Starting all services (production)..."
	docker compose up -d

docker-up-build: ## 🐳 Build and start all services (production)
	@echo "🐳 Building and starting all services (production)..."
	docker compose up -d --build

docker-down: ## 🐳 Stop production services
	@echo "🐳 Stopping production services..."
	docker compose down

docker-down-v: ## 🐳 Stop production services and remove volumes
	@echo "🐳 Stopping production services and removing volumes..."
	docker compose down -v

docker-logs: ## 🐳 Show logs from production services
	@echo "🐳 Showing production logs..."
	docker compose logs -f

docker-ps: ## 🐳 Show running production containers
	@echo "🐳 Running production containers:"
	docker compose ps

docker-restart: ## 🐳 Restart all production services
	@echo "🐳 Restarting all production services..."
	docker compose restart

docker-build: ## 🐳 Build all production Docker images
	@echo "🐳 Building all production Docker images..."
	docker compose build

docker-clean: ## 🐳 Remove all production Docker resources
	@echo "🐳 Cleaning production Docker resources..."
	docker compose down -v --rmi all

# ============================================================================
# 🐳 DOCKER COMMANDS (Development)
# ============================================================================

docker-dev: ## 🐳 Start development environment (hot-reload)
	@echo "🐳 Starting development environment..."
	docker compose -f compose.dev.yml up -d

docker-dev-build: ## 🐳 Build and start development environment
	@echo "🐳 Building and starting development environment..."
	docker compose -f compose.dev.yml up -d --build

docker-dev-down: ## 🐳 Stop development services
	@echo "🐳 Stopping development services..."
	docker compose -f compose.dev.yml down

docker-dev-down-v: ## 🐳 Stop development services and remove volumes
	@echo "🐳 Stopping development services and removing volumes..."
	docker compose -f compose.dev.yml down -v

docker-dev-logs: ## 🐳 Show logs from development services
	@echo "🐳 Showing development logs..."
	docker compose -f compose.dev.yml logs -f

docker-dev-ps: ## 🐳 Show running development containers
	@echo "🐳 Running development containers:"
	docker compose -f compose.dev.yml ps

docker-dev-restart: ## 🐳 Restart all development services
	@echo "🐳 Restarting all development services..."
	docker compose -f compose.dev.yml restart

docker-dev-clean: ## 🐳 Remove all development Docker resources
	@echo "🐳 Cleaning development Docker resources..."
	docker compose -f compose.dev.yml down -v --rmi all

# ============================================================================
# 🐳 DOCKER UTILITIES
# ============================================================================

docker-logs-service: ## 🐳 Show logs for specific service (SERVICE=watchlist)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-logs-service SERVICE=watchlist"; \
		exit 1; \
	fi
	docker compose logs -f $(SERVICE)

docker-restart-service: ## 🐳 Restart specific service (SERVICE=watchlist)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-restart-service SERVICE=watchlist"; \
		exit 1; \
	fi
	docker compose restart $(SERVICE)

docker-pull: ## 🐳 Pull latest base images
	@echo "🐳 Pulling latest base images..."
	docker compose pull

docker-shell: ## 🐳 Open shell in service container (SERVICE=watchlist)
	@if [ -z "$(SERVICE)" ]; then \
		echo "❌ Error: Please specify SERVICE. Example: make docker-shell SERVICE=watchlist"; \
		exit 1; \
	fi
	docker compose exec $(SERVICE) sh

# ============================================================================
# 🐳 DOCKER INDIVIDUAL SERVICES (Production)
# ============================================================================

docker-volumeprofile: ## 🐳 Start only Volume Profile Service (production)
	@echo "🐳 Starting Volume Profile Service..."
	docker compose up -d redis volumeprofile

docker-execution: ## 🐳 Start only Execution Service (production)
	@echo "🐳 Starting Execution Service..."
	docker compose up -d redis execution

docker-order-manager: ## 🐳 Start only Order Manager (production)
	@echo "🐳 Starting Order Manager..."
	docker compose up -d redis order_manager

docker-infra: ## 🐳 Start only infrastructure (Redis)
	@echo "🐳 Starting infrastructure services..."
	docker compose up -d redis

docker-server: ## 🐳 Start only Web Server (production)
	@echo "🐳 Starting Web Server..."
	docker compose up -d server

# Quick Docker shortcuts
dc-up: docker-up ## 🔥 Quick shortcut for docker-up
dc-down: docker-down ## 🔥 Quick shortcut for docker-down
dc-logs: docker-logs ## 🔥 Quick shortcut for docker-logs
dc-ps: docker-ps ## 🔥 Quick shortcut for docker-ps
dc-dev: docker-dev ## 🔥 Quick shortcut for docker-dev

# ============================================================================
# 📊 UTILITIES
# ============================================================================

fetch-markets: ## 📊 Fetch market details from CoinDCX for all symbols
	@echo "📊 Fetching market details..."
	go run ./cmd/cli/fetch-markets --config ./configs/swing/shared.yaml --output ./server/static/markets_details.json
