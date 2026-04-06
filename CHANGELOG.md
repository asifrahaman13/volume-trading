# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.1.1] - 2026-03-21

### Fixed
- **BOS detection logic**: Removed extension loop that was skipping intermediate BOS levels. Each BOS is now simply the candle that closes below/above the previous level
- **Swing validation for BOS**: Relaxed swing validation to allow BOS points near the end of candle data (only requires left-side validation when near data boundary)

### Changed
- **Chart auto-refresh**: Charts now auto-refresh every 2 seconds (always on, no toggle)
- **Chart toolbar reordered**: Buttons now in order: Market Structure, Zones, Liquidity, Watchlist, LTF BOS, Execution, Order Manager
- **Removed Load Chart button**: Chart loads automatically on symbol/timeframe change

## [Unreleased]

### Added
- **Redis Data Samples documentation**: New `docs/guides/redis-data-samples.md` with comprehensive examples of data structures stored by each service
- **ATR-based swing point validation**: New filter for swing points requiring significant price movement (configurable via `atr_swing_validation`, `atr_swing_multiplier`, `atr_swing_period`)
- **Two-swing-point CHOCH requirement**: Direction Service CHOCH detection now requires TWO swing points to be broken (not just one) for more reliable trend reversal signals
- **ATR-based Order Block zone selection**: Order Block zones dynamically use body (Open/Close) or full range (High/Low) based on candle volatility relative to ATR
- **CHOCH Exhaustion Algorithm**: Alternative CHOCH detection method based on trend exhaustion patterns (Algorithm 2)
- Comprehensive test suite in `tests/` directory
- Docker development environment with hot-reload (Air)
- IST timezone support for development containers
- **Order Block opposite candle tolerance**: New `order_block_max_opposite_in_move` config parameter allows N opposite candles within an impulsive move sequence (default: 1)
- **Zone Rejection confirmation pattern**: New LTF confirmation pattern where a candle touches the zone and the next candle closes in the trade direction
- **FVG filtering based on Order Block impulsive moves**: FVGs that form within an Order Block's impulsive move range are automatically discarded (OB is prioritized as superior entry)
- **Impulsive move tracking for Order Blocks**: `ImpulsiveStartIdx` and `ImpulsiveEndIdx` fields added to track the full impulsive move range

### Changed
- **Go version upgraded**: 1.24 → 1.26.1 (go.mod, all Dockerfiles)
- **OpenTelemetry upgraded**: otel/sdk/log v0.4.0 → v0.18.0 (and related packages to v1.42.0)
- **Server code reorganized**: Split monolithic `api.go` into proper structure with `dto/`, `handlers/{account,market,trades}/`, and `routes/`
- **Project renamed**: `go-scalping` → `quant-trading` (module name, app labels, documentation)
- **Direction Service CHOCH algorithm**: Now requires breaking TWO swing points before the extreme for a valid CHOCH, reducing false signals
- **Swing point validation**: Added ATR-based validation requiring price movement of `atr_swing_multiplier × ATR` on both sides of a swing point
- **Order Block zone boundaries**: Zones now use candle body when range exceeds `order_block_atr_multiplier × ATR`, otherwise full range
- **Stop Loss placement algorithm (BREAKING)**: SL is now placed at the latest **valid** swing point before the entry pattern, not the extreme swing point
  - For Long trades: SL at latest swing LOW that is BELOW entry price
  - For Short trades: SL at latest swing HIGH that is ABOVE entry price
  - Applies to all entry types: FVG and Order Block
  - Patterns are rejected if no valid swing point exists (no fallbacks)
- **Removed CHOCH Direct Entry**: CHOCH is now only used for confirmation, not as a direct entry method
- **CHOCH Confirmation algorithm**: Made more lenient - confirming swing (LH/HL) can now be before OR after the CHOCH break, not just after
- **Order Block displacement calculation**: Now measures directional movement from OB candle body (not full range) to the extreme point of the impulsive move
  - Bearish OB: Displacement = OB Low → Lowest point of impulsive sequence
  - Bullish OB: Displacement = OB High → Highest point of impulsive sequence
  - This prevents wick-inflated ranges from causing false positives
- **Order Block impulsive sequence detection**: Rewritten to allow configurable opposite candles within the move, making detection more robust for real market conditions
- **Order Block detection start point**: Now starts 5 candles before the extreme swing point to capture OB candles that form just before the swing high/low
- **Order Block invalidation rule**: Invalidation check now only considers candles AFTER the impulsive move ends (`ImpulsiveEndIdx + 1`), not candles within the impulsive move itself
- **Execution service zone entry logic**: Refactored to check if ANY candle touched/penetrated the zone (not just current price in zone)
- **Engulfing pattern detection**: Now scans ALL available candles instead of just the last two
- **Engulfing pattern tolerance**: Added 0.1% tolerance to body engulfment check to account for small price gaps
- Standardized candle color handling with `CandleColorBullish` and `CandleColorBearish` constants
- Removed all hardcoded default values from code - all config values must be explicitly set in YAML files

### Fixed
- Air hot-reload configuration for Docker volumes
- VCS build errors in containerized development
- Go 1.24 compatibility for Air tool
- **Order Block index adjustment**: `ImpulsiveStartIdx` and `ImpulsiveEndIdx` are now properly adjusted when converting from sliced candle array indices back to original array indices
- **ATR period dependency**: Fixed issue where `FindSwingPoints` would return nil when `FilterManipulation` was enabled but `ATRSwingPeriod` was not set (now defaults to 14)

### Code Organization
- Moved `ConfirmationResult` and `EntryZone` structs to `internal/models/pattern.go`
- Moved `Position` and `ZoneGeneratorConfig` structs to `internal/models/execution.go`
- Added comprehensive interfaces to `internal/interfaces/services.go`:
  - `ConfirmationDetector`, `ZoneRejectionDetector`, `EngulfingDetector`, `RejectionWickDetector`
  - `EntryZoneFinder`, `ATRCalculator`
  - `CHOCHDetector`, `OrderBlockDetector`, `FVGDetector`

### Documentation
- Updated Direction Service documentation with ATR swing validation and two-swing CHOCH requirement
- Updated Swing Points documentation with ATR-based validation algorithm
- Updated Order Block documentation with ATR-based zone selection
- Updated Watchlist Service documentation with CHOCH algorithms
- Added comprehensive "Stop Loss and Take Profit Placement" section to `docs/algorithm.md`
- Updated Table of Contents with new SL/TP section

## [3.0.0] - 2026-02-17

### Added
- **Quantitative Trading Strategy**: Complete market structure implementation
  - CHOCH (Change of Character) detection and confirmation
  - Order Block recognition with 3-candle formations
  - Fair Value Gap (FVG) analysis with ATR validation
  - 50% mitigation entries for precise positioning
- **Multi-Exchange Architecture**: Support for multiple exchanges in parallel
  - Exchange-specific Redis key isolation
  - Modular exchange adapter pattern
  - CoinDCX futures integration
- **Four-Service Architecture**:
  - Direction Service: 4H market structure analysis
  - Liquidation Service: 4H liquidity zone identification
  - Execution Service: 5M pattern detection and trade execution
  - Order Manager Service: Stale order cleanup
- **Docker Support**:
  - Production Docker Compose configuration
  - Development environment with hot-reload
  - Multi-stage Dockerfile builds
- **Configuration System**:
  - Split YAML configuration files
  - Environment variable overrides
  - Per-exchange settings support
- **Risk Management**:
  - Configurable TP multipliers by pattern type
  - Liquidity zone-based stop losses
  - Position size limits and caps

### Changed
- Migrated from Python to Go for performance
- Restructured codebase with clean architecture
- Separated concerns into distinct services

### Security
- API key isolation per exchange
- Redis authentication support
- MongoDB connection security

## [2.0.0] - 2025-12-01

### Added
- Initial Go implementation
- Basic pattern detection
- Single exchange support

### Deprecated
- Python-based trading engine

## [1.0.0] - 2025-06-01

### Added
- Original Python implementation
- Basic swing analysis
- Manual trade execution

---

## Version History Summary

| Version | Date       | Highlights                          |
|---------|------------|-------------------------------------|
| 3.0.0   | 2026-02-17 | Quant Strategy, Multi-exchange, Docker    |
| 2.0.0   | 2025-12-01 | Go migration, Basic patterns        |
| 1.0.0   | 2025-06-01 | Initial Python release              |
