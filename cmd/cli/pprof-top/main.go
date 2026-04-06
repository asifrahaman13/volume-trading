// Command pprof-top shows top consumers from a pprof profile.
//
// Usage:
//
//	go run ./cmd/cli/pprof-top profiles/execution_cpu.prof
//	go run ./cmd/cli/pprof-top --lines 20 profiles/watchlist_heap.prof
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
)

func main() {
	lines := flag.Int("lines", 10, "Number of top entries to show")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		fmt.Println("❌ Error: specify profile file path")
		fmt.Println()
		fmt.Println("Usage:")
		fmt.Println("  go run ./cmd/cli/pprof-top profiles/execution_cpu.prof")
		fmt.Println("  go run ./cmd/cli/pprof-top --lines 20 profiles/watchlist_heap.prof")
		os.Exit(1)
	}

	profilePath := args[0]

	// Check if file exists
	if _, err := os.Stat(profilePath); os.IsNotExist(err) {
		fmt.Printf("❌ Profile file not found: %s\n", profilePath)
		os.Exit(1)
	}

	fmt.Printf("📊 Top %d consumers from %s:\n\n", *lines, profilePath)

	// Run go tool pprof -top
	cmd := exec.Command("go", "tool", "pprof", fmt.Sprintf("-top=%d", *lines), profilePath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		fmt.Printf("❌ Failed to run pprof: %v\n", err)
		os.Exit(1)
	}
}
