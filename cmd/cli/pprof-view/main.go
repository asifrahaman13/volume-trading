// Command pprof-view opens a pprof profile in the browser.
//
// Usage:
//
//	go run ./cmd/cli/pprof-view profiles/execution_cpu.prof
//	go run ./cmd/cli/pprof-view --port 8081 profiles/watchlist_heap.prof
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	port := flag.Int("port", 8080, "HTTP port for pprof web UI")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		fmt.Println("❌ Error: specify profile file path")
		fmt.Println()
		fmt.Println("Usage:")
		fmt.Println("  go run ./cmd/cli/pprof-view profiles/execution_cpu.prof")
		fmt.Println("  go run ./cmd/cli/pprof-view --port 8081 profiles/watchlist_heap.prof")
		os.Exit(1)
	}

	profilePath := args[0]

	// Check if file exists
	if _, err := os.Stat(profilePath); os.IsNotExist(err) {
		fmt.Printf("❌ Profile file not found: %s\n", profilePath)
		os.Exit(1)
	}

	absPath, _ := filepath.Abs(profilePath)
	fmt.Printf("📊 Opening %s in browser at http://localhost:%d\n", absPath, *port)
	fmt.Println("   Press Ctrl+C to stop")

	// Run go tool pprof
	cmd := exec.Command("go", "tool", "pprof", fmt.Sprintf("-http=:%d", *port), profilePath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		fmt.Printf("❌ Failed to run pprof: %v\n", err)
		os.Exit(1)
	}
}
