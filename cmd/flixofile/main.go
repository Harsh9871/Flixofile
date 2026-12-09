// Command flixofile launches the Flixofile web file manager in the foreground.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Harsh9871/Flixofile/internal/config"
)

func main() {
	cfg, err := config.ParseFlags(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "flixofile: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mode := "read-write"
	if cfg.ReadOnly {
		mode = "read-only"
	}

	fmt.Printf("Flixofile\n\n")
	fmt.Printf("Status:    Initialized (Step 1: Config & Lifecycle)\n")
	fmt.Printf("Address:   %s\n", cfg.URL())
	fmt.Printf("Root:      %s\n", cfg.RootDir)
	fmt.Printf("Mode:      %s\n\n", mode)
	fmt.Printf("Press Ctrl+C to stop Flixofile.\n")

	<-ctx.Done()
	fmt.Println("\nShutting down Flixofile...")
}
