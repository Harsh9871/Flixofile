// Package config handles runtime configuration, defaults, and CLI flags for Flixofile.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	defaultHost             = "127.0.0.1"
	defaultPort             = 8765
	defaultRotationInterval = 60 * time.Second
	defaultSessionTTL       = 30 * time.Minute
	defaultMaxUploadMB      = 100
	bytesPerMiB             = 1 << 20
)

// Config holds the runtime settings for a Flixofile server instance.
type Config struct {
	RootDir          string
	Host             string
	Port             int
	ReadOnly         bool
	AllowRoot        bool
	RotationInterval time.Duration
	SessionTTL       time.Duration
	MaxUploadBytes   int64
}

// Address returns the host:port listen address.
func (c Config) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

// URL returns the base HTTP URL for accessing the server.
func (c Config) URL() string {
	return fmt.Sprintf("http://%s", c.Address())
}

// Default returns a Config populated with zero-configuration defaults.
func Default() (Config, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, fmt.Errorf("detect working directory: %w", err)
	}

	return Config{
		RootDir:          cwd,
		Host:             defaultHost,
		Port:             defaultPort,
		ReadOnly:         false,
		AllowRoot:        false,
		RotationInterval: defaultRotationInterval,
		SessionTTL:       defaultSessionTTL,
		MaxUploadBytes:   defaultMaxUploadMB * bytesPerMiB,
	}, nil
}

// ParseFlags parses CLI arguments on top of Default() and validates the result.
func ParseFlags(args []string) (Config, error) {
	return parseFlagsWith(args, os.Geteuid(), os.Stderr)
}

func parseFlagsWith(args []string, euid int, errOut io.Writer) (Config, error) {
	cfg, err := Default()
	if err != nil {
		return Config{}, err
	}

	fs := flag.NewFlagSet("flixofile", flag.ContinueOnError)
	fs.SetOutput(errOut)

	var maxUploadMB int64
	fs.StringVar(&cfg.RootDir, "root", cfg.RootDir, "root directory to manage (default: current directory)")
	fs.IntVar(&cfg.Port, "port", cfg.Port, "TCP port to listen on")
	fs.BoolVar(&cfg.ReadOnly, "read-only", cfg.ReadOnly, "disable file edits, uploads, creation, renaming, and deletion")
	fs.BoolVar(&cfg.AllowRoot, "allow-root", cfg.AllowRoot, "allow running as the root user (not recommended)")
	fs.Int64Var(&maxUploadMB, "max-upload-mb", defaultMaxUploadMB, "maximum upload size per request in MiB")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	cfg.MaxUploadBytes = maxUploadMB * bytesPerMiB
	return validate(cfg, euid)
}

func validate(cfg Config, euid int) (Config, error) {
	if euid == 0 && !cfg.AllowRoot {
		return Config{}, errors.New("refusing to run as root by default; run as a non-root user or pass --allow-root")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("invalid port %d: must be between 1 and 65535", cfg.Port)
	}
	if cfg.MaxUploadBytes <= 0 {
		return Config{}, errors.New("max-upload-mb must be greater than 0")
	}

	absRoot, err := filepath.Abs(cfg.RootDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve root directory: %w", err)
	}

	info, err := os.Stat(absRoot)
	if err != nil {
		return Config{}, fmt.Errorf("access root directory %q: %w", absRoot, err)
	}
	if !info.IsDir() {
		return Config{}, fmt.Errorf("root path %q is not a directory", absRoot)
	}

	cfg.RootDir = absRoot
	return cfg, nil
}
