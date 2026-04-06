# Performance Profiling

This guide covers CPU, memory, and goroutine profiling for the trading system using Go's built-in pprof tooling and the CLI tools.

## Quick Start

```bash
# Profile specific services (30 second CPU profile)
make profile-execution
make profile-watchlist
make profile-liquidation
make profile-direction
make profile-order-manager

# View profiles
make pprof-view FILE=profiles/execution_cpu.prof
make pprof-top FILE=profiles/execution_cpu.prof
```

---

## CLI Tools

All profiling is done via Go CLI tools under `cmd/cli/`:

### Profile Collection

```bash
# Profile a service (CPU, 30 seconds)
go run ./cmd/cli/profile --service execution --type cpu --duration 30

# Profile types: cpu, heap, goroutine, allocs, block, mutex, trace
go run ./cmd/cli/profile --service watchlist --type heap
go run ./cmd/cli/profile --service liquidation --type goroutine

# Use port directly
go run ./cmd/cli/profile --port 6061 --type cpu --duration 60
```

### View Profiles

```bash
# Interactive web UI (opens browser at :8080)
go run ./cmd/cli/pprof-view profiles/execution_cpu.prof

# Custom port
go run ./cmd/cli/pprof-view --port 8081 profiles/watchlist_heap.prof
```

### Top Consumers

```bash
# Show top 10 consumers
go run ./cmd/cli/pprof-top profiles/execution_cpu.prof

# Show top 20
go run ./cmd/cli/pprof-top --lines 20 profiles/watchlist_heap.prof
```

---

## pprof Ports

Each service runs its own pprof server on a dedicated port:

| Service | pprof Port | Makefile Command |
|---------|------------|------------------|
| Web Server | 3000 | `make profile-server` |
| Execution | 6061 | `make profile-execution` |
| Watchlist | 6062 | `make profile-watchlist` |
| Liquidation | 6063 | `make profile-liquidation` |
| Direction | 6064 | `make profile-direction` |
| Order Manager | 6065 | `make profile-order-manager` |

### pprof Endpoints

All services expose these endpoints:

```
http://localhost:<port>/debug/pprof/           # Index
http://localhost:<port>/debug/pprof/profile    # CPU profile (30s default)
http://localhost:<port>/debug/pprof/heap       # Heap/memory profile
http://localhost:<port>/debug/pprof/goroutine  # Goroutine profile
http://localhost:<port>/debug/pprof/allocs     # Allocation profile
http://localhost:<port>/debug/pprof/block      # Block profile
http://localhost:<port>/debug/pprof/mutex      # Mutex profile
http://localhost:<port>/debug/pprof/trace      # Execution trace
```

---

## Profile Types

### CPU Profile

Captures where the program spends CPU time.

```bash
# Via make
make profile-execution

# Via CLI
go run ./cmd/cli/profile --service execution --type cpu --duration 30

# Manual
curl "http://localhost:6061/debug/pprof/profile?seconds=30" > cpu.prof
```

**Best for**: Finding hot functions, optimization targets, CPU bottlenecks.

### Heap Profile

Captures current memory allocations (live objects).

```bash
# Via CLI
go run ./cmd/cli/profile --service execution --type heap

# Manual
curl "http://localhost:6061/debug/pprof/heap" > heap.prof
```

**Best for**: Finding memory leaks, high memory usage, allocation patterns.

### Allocation Profile

Captures all allocations since program start (including freed memory).

```bash
go run ./cmd/cli/profile --service execution --type allocs
```

**Best for**: Finding allocation-heavy code paths, GC pressure sources.

### Goroutine Profile

Captures stack traces of all current goroutines.

```bash
go run ./cmd/cli/profile --service execution --type goroutine
```

**Best for**: Finding goroutine leaks, deadlocks, concurrency issues.

### Execution Trace

Captures detailed execution events for trace analysis.

```bash
go run ./cmd/cli/profile --service execution --type trace --duration 5

# View trace
go tool trace profiles/execution_trace.trace
```

**Best for**: Understanding scheduling, latency, GC pauses, syscalls.

---

## Analyzing Profiles

### Interactive Web UI

```bash
# Via make
make pprof-view FILE=profiles/execution_cpu.prof

# Via CLI
go run ./cmd/cli/pprof-view profiles/execution_cpu.prof

# Direct go tool
go tool pprof -http=:8080 profiles/execution_cpu.prof
```

The web UI provides:
- **Graph**: Visual call graph
- **Flame Graph**: Flame graph visualization
- **Top**: Top functions by resource usage
- **Source**: Annotated source code
- **Disassembly**: Annotated assembly

### Command Line

```bash
# Via make
make pprof-top FILE=profiles/execution_cpu.prof

# Via CLI
go run ./cmd/cli/pprof-top profiles/execution_cpu.prof
go run ./cmd/cli/pprof-top --lines 20 profiles/execution_heap.prof

# Direct go tool
go tool pprof -top profiles/execution_cpu.prof
```

### Common pprof Commands

```bash
# In interactive mode:
go tool pprof profiles/execution_cpu.prof
(pprof) top10           # Top 10 functions
(pprof) top20 -cum      # Top 20 by cumulative time
(pprof) list funcName   # Show source for function
(pprof) web             # Open graph in browser
(pprof) weblist funcName # Show annotated source in browser
(pprof) pdf             # Generate PDF report
```

---

## Makefile Commands

```bash
# Service-specific profiling (CPU, 30 seconds)
make profile-execution
make profile-watchlist
make profile-liquidation
make profile-direction
make profile-order-manager
make profile-server

# View and analyze
make pprof-view FILE=profiles/execution_cpu.prof
make pprof-top FILE=profiles/execution_cpu.prof

# Clean profiles
make profile-clean
```

---

## Profile Comparison

```bash
# Compare two CPU profiles
go tool pprof -base profiles/cpu_before.prof profiles/cpu_after.prof

# Show difference
go tool pprof -diff_base=profiles/cpu_before.prof profiles/cpu_after.prof
```

---

## Best Practices

### When to Profile

1. **CPU Profile**: When response times are slow or CPU usage is high
2. **Heap Profile**: When memory usage grows unexpectedly
3. **Goroutine Profile**: When goroutine count keeps increasing
4. **Trace**: When investigating latency spikes or scheduling issues

### Profiling Tips

1. **Warm up first**: Let the service run for a few minutes before profiling
2. **Generate load**: Make requests during CPU profiling to capture real work
3. **Multiple samples**: Collect several profiles to identify consistent patterns
4. **Compare profiles**: Use `-base` flag to compare before/after optimization

### Production Profiling

pprof endpoints are safe for production use:
- CPU profiling has minimal overhead when not active
- Heap/goroutine profiles are point-in-time snapshots
- Consider restricting access in production (firewall, auth)

---

## Troubleshooting

### pprof Not Available

```bash
# Check if pprof is enabled
curl http://localhost:6061/debug/pprof/

# If connection refused, the service isn't running
# Start the service first: make execution
```

### Empty Profiles

```bash
# CPU profile empty? Generate load during collection
# Run requests while profiling
```

### High Memory Usage

```bash
# Check heap profile
go run ./cmd/cli/profile --service execution --type heap
make pprof-view FILE=profiles/execution_heap.prof

# Look for:
# - Large allocations (inuse_space)
# - Many small allocations (inuse_objects)
# - Growing allocations over time
```

### Goroutine Leak

```bash
# Check goroutine count over time
watch -n 5 'curl -s http://localhost:6061/debug/pprof/goroutine?debug=1 | head -1'

# If count keeps growing, collect goroutine profile
go run ./cmd/cli/profile --service execution --type goroutine
```

---

## CLI Tool Reference

### cmd/cli/profile

Collect pprof profiles from running services.

```bash
go run ./cmd/cli/profile [flags]

Flags:
  --service string   Service name (execution, watchlist, liquidation, direction, order-manager, server)
  --port int         Direct port number (overrides --service)
  --type string      Profile type: cpu, heap, goroutine, allocs, block, mutex, trace (default "cpu")
  --duration int     Duration in seconds for cpu/trace profiles (default 30)
  --output string    Output file path (default: profiles/<service>_<type>.prof)
```

### cmd/cli/pprof-view

Open a pprof profile in the browser.

```bash
go run ./cmd/cli/pprof-view [flags] <profile-file>

Flags:
  --port int   HTTP port for pprof web UI (default 8080)
```

### cmd/cli/pprof-top

Show top consumers from a pprof profile.

```bash
go run ./cmd/cli/pprof-top [flags] <profile-file>

Flags:
  --lines int   Number of top entries to show (default 10)
```

---

## Related Documentation

- [Architecture Overview](./architecture.md)
- [Configuration Reference](./configuration.md)
- [Trading Profiles](./trading-profiles.md)
