// Command flixofile launches the Flixofile web file manager in the foreground.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Harsh9871/Flixofile/internal/auth"
	"github.com/Harsh9871/Flixofile/internal/config"
	"github.com/Harsh9871/Flixofile/internal/fs"
	"github.com/Harsh9871/Flixofile/internal/server"
)

func main() {
	cfg, err := config.ParseFlags(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		if errors.Is(err, config.ErrVersionRequested) {
			fmt.Printf("flixofile %s\n", config.Version)
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "flixofile: %v\n", err)
		os.Exit(1)
	}

	store, err := fs.Open(cfg.RootDir, cfg.ReadOnly)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flixofile: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	authMgr, initialCreds, err := auth.NewManager(cfg.SessionTTL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flixofile: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := server.New(cfg, store, authMgr)

	printBanner(cfg, store.ReadOnly(), initialCreds)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		rotateCredentialsLoop(ctx, authMgr, cfg.RotationInterval)
	}()

	if err := srv.ListenAndServe(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "flixofile: server error: %v\n", err)
		stop()
		wg.Wait()
		os.Exit(1)
	}

	wg.Wait()
	fmt.Println("\nFlixofile stopped. All sessions revoked.")
}

func printBanner(cfg config.Config, readOnly bool, creds auth.Credentials) {
	mode := "read-write"
	if readOnly {
		mode = "read-only"
	}

	fmt.Printf("Flixofile\n\n")
	fmt.Printf("Server:    Running\n")
	fmt.Printf("Access:    %s\n", cfg.Mode)
	fmt.Printf("Address:   %s\n", cfg.URL())
	if cfg.Mode == config.ModeLAN {
		for _, ip := range localLANIPs() {
			scheme := "http"
			if cfg.TLSEnabled() {
				scheme = "https"
			}
			fmt.Printf("LAN URL:   %s://%s:%d\n", scheme, ip, cfg.Port)
		}
	}
	fmt.Printf("Root:      %s\n", cfg.RootDir)
	fmt.Printf("Mode:      %s\n\n", mode)
	if cfg.Mode == config.ModeLAN && !cfg.TLSEnabled() {
		fmt.Printf("Notice:    LAN mode is active over HTTP (private network clients only).\n\n")
	} else if cfg.Mode == config.ModePublic {
		fmt.Printf("Notice:    Public HTTPS mode acknowledged by user.\n\n")
	}
	fmt.Printf("Username:  %s\n", creds.Username)
	fmt.Printf("Password:  %s\n\n", creds.Password)
	fmt.Printf("Credentials rotate every %s.\n\n", cfg.RotationInterval)
	fmt.Printf("Press Ctrl+C to stop Flixofile.\n")
}

func localLANIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var ips []string
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		if v4 := ipNet.IP.To4(); v4 != nil {
			ips = append(ips, v4.String())
		}
	}
	return ips
}

func rotateCredentialsLoop(ctx context.Context, authMgr *auth.Manager, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			creds, err := authMgr.Rotate()
			if err != nil {
				fmt.Fprintf(os.Stderr, "flixofile: credential rotation failed: %v\n", err)
				continue
			}
			fmt.Printf("\n[%s] Credentials rotated\n", time.Now().Format("15:04:05"))
			fmt.Printf("Username:  %s\n", creds.Username)
			fmt.Printf("Password:  %s\n", creds.Password)
		}
	}
}
