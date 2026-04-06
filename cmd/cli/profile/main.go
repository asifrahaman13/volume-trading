// Command profile collects pprof profiles from running services.
//
// Usage:
//
//	go run ./cmd/cli/profile --service execution --type cpu --duration 30
//	go run ./cmd/cli/profile --service watchlist --type heap
//	go run ./cmd/cli/profile --port 6061 --type cpu
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

var servicePorts = map[string]int{
	"server":        3000,
	"web":           3000,
	"execution":     6061,
	"exec":          6061,
	"watchlist":     6062,
	"wl":            6062,
	"liquidation":   6063,
	"liq":           6063,
	"direction":     6064,
	"dir":           6064,
	"order-manager": 6065,
	"om":            6065,
}

func main() {
	service := flag.String("service", "", "Service name (execution, watchlist, liquidation, direction, order-manager, server)")
	port := flag.Int("port", 0, "Direct port number (overrides --service)")
	profileType := flag.String("type", "cpu", "Profile type: cpu, heap, goroutine, allocs, block, mutex, trace")
	duration := flag.Int("duration", 30, "Duration in seconds (for cpu and trace profiles)")
	output := flag.String("output", "", "Output file path (default: profiles/<service>_<type>.prof)")
	flag.Parse()

	// Determine port
	targetPort := *port
	serviceName := *service

	if targetPort == 0 {
		if serviceName == "" {
			fmt.Println("❌ Error: specify --service or --port")
			fmt.Println()
			fmt.Println("Available services:")
			fmt.Println("  execution, watchlist, liquidation, direction, order-manager, server")
			fmt.Println()
			fmt.Println("Examples:")
			fmt.Println("  go run ./cmd/cli/profile --service execution --type cpu")
			fmt.Println("  go run ./cmd/cli/profile --service watchlist --type heap")
			fmt.Println("  go run ./cmd/cli/profile --port 6061 --type cpu --duration 60")
			os.Exit(1)
		}

		p, ok := servicePorts[serviceName]
		if !ok {
			fmt.Printf("❌ Unknown service: %s\n", serviceName)
			fmt.Println("Available: execution, watchlist, liquidation, direction, order-manager, server")
			os.Exit(1)
		}
		targetPort = p
	} else {
		serviceName = fmt.Sprintf("port%d", targetPort)
	}

	// Build URL
	var url string
	switch *profileType {
	case "cpu":
		url = fmt.Sprintf("http://localhost:%d/debug/pprof/profile?seconds=%d", targetPort, *duration)
	case "trace":
		url = fmt.Sprintf("http://localhost:%d/debug/pprof/trace?seconds=%d", targetPort, *duration)
	case "heap", "goroutine", "allocs", "block", "mutex":
		url = fmt.Sprintf("http://localhost:%d/debug/pprof/%s", targetPort, *profileType)
	default:
		fmt.Printf("❌ Unknown profile type: %s\n", *profileType)
		fmt.Println("Available: cpu, heap, goroutine, allocs, block, mutex, trace")
		os.Exit(1)
	}

	// Determine output path
	outputPath := *output
	if outputPath == "" {
		if err := os.MkdirAll("profiles", 0755); err != nil {
			fmt.Printf("❌ Failed to create profiles directory: %v\n", err)
			os.Exit(1)
		}
		ext := "prof"
		if *profileType == "trace" {
			ext = "trace"
		}
		outputPath = filepath.Join("profiles", fmt.Sprintf("%s_%s.%s", serviceName, *profileType, ext))
	}

	// Check if service is running
	checkURL := fmt.Sprintf("http://localhost:%d/debug/pprof/", targetPort)
	resp, err := http.Get(checkURL)
	if err != nil {
		fmt.Printf("❌ Service not running on port %d\n", targetPort)
		fmt.Println("   Make sure the service is started first")
		os.Exit(1)
	}
	resp.Body.Close()

	// Collect profile
	if *profileType == "cpu" || *profileType == "trace" {
		fmt.Printf("📊 Collecting %s profile from port %d for %ds...\n", *profileType, targetPort, *duration)
	} else {
		fmt.Printf("📊 Collecting %s profile from port %d...\n", *profileType, targetPort)
	}

	startTime := time.Now()
	resp, err = http.Get(url)
	if err != nil {
		fmt.Printf("❌ Failed to collect profile: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		fmt.Printf("❌ Server returned status %d\n", resp.StatusCode)
		os.Exit(1)
	}

	// Save to file
	file, err := os.Create(outputPath)
	if err != nil {
		fmt.Printf("❌ Failed to create output file: %v\n", err)
		os.Exit(1)
	}
	defer file.Close()

	written, err := io.Copy(file, resp.Body)
	if err != nil {
		fmt.Printf("❌ Failed to write profile: %v\n", err)
		os.Exit(1)
	}

	elapsed := time.Since(startTime)
	absPath, _ := filepath.Abs(outputPath)

	fmt.Printf("✅ Profile saved: %s (%d bytes, %v)\n", absPath, written, elapsed.Round(time.Millisecond))
	fmt.Println()
	fmt.Println("View commands:")
	fmt.Printf("  go tool pprof -http=:8080 %s    # Interactive web UI\n", outputPath)
	fmt.Printf("  go tool pprof -top %s           # Top consumers\n", outputPath)
	if *profileType == "trace" {
		fmt.Printf("  go tool trace %s                # Trace viewer\n", outputPath)
	}
}
