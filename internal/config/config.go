// Package config handles runtime configuration, defaults, and CLI flags for Flixofile.
package config

import (
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Version is overridden at link time via -ldflags "-X github.com/Harsh9871/Flixofile/internal/config.Version=...".
var Version = "dev"

// ErrVersionRequested indicates the user passed --version.
var ErrVersionRequested = errors.New("version requested")

// AccessMode controls which network interfaces and security gates Flixofile uses.
type AccessMode string

const (
	ModeLocalhost AccessMode = "localhost"
	ModeLAN       AccessMode = "lan"
	ModePublic    AccessMode = "public"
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
	RootDir           string
	Mode              AccessMode
	Host              string
	Port              int
	ReadOnly          bool
	AllowRoot         bool
	TLSCert           string
	TLSKey            string
	AcknowledgePublic bool
	RotationInterval  time.Duration
	SessionTTL        time.Duration
	MaxUploadBytes    int64
}

// Address returns the host:port listen address.
func (c Config) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

// TLSEnabled reports whether HTTPS certificate and key paths are configured.
func (c Config) TLSEnabled() bool {
	return c.TLSCert != "" && c.TLSKey != ""
}

// URL returns the base HTTP or HTTPS URL for accessing the server.
func (c Config) URL() string {
	scheme := "http"
	if c.TLSEnabled() {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, c.Address())
}

// Default returns a Config populated with zero-configuration defaults.
func Default() (Config, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, fmt.Errorf("detect working directory: %w", err)
	}

	return Config{
		RootDir:          cwd,
		Mode:             ModeLocalhost,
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

	var modeStr string
	var hostOverride string
	var maxUploadMB int64
	var showVersion bool

	fs.BoolVar(&showVersion, "version", false, "print flixofile version and exit")
	fs.StringVar(&cfg.RootDir, "root", cfg.RootDir, "root directory to manage (default: current directory)")
	fs.StringVar(&modeStr, "mode", string(cfg.Mode), "access mode: localhost, lan, or public")
	fs.StringVar(&hostOverride, "host", "", "bind address override (defaults: 127.0.0.1 for localhost, 0.0.0.0 for lan/public)")
	fs.IntVar(&cfg.Port, "port", cfg.Port, "TCP port to listen on")
	fs.BoolVar(&cfg.ReadOnly, "read-only", cfg.ReadOnly, "disable file edits, uploads, creation, renaming, and deletion")
	fs.BoolVar(&cfg.AllowRoot, "allow-root", cfg.AllowRoot, "allow running as the root user (not recommended)")
	fs.StringVar(&cfg.TLSCert, "tls-cert", "", "path to PEM-encoded TLS certificate (required for public mode)")
	fs.StringVar(&cfg.TLSKey, "tls-key", "", "path to PEM-encoded TLS private key (required for public mode)")
	fs.BoolVar(&cfg.AcknowledgePublic, "acknowledge-public", false, "explicitly acknowledge exposing Flixofile to the public internet")
	fs.Int64Var(&maxUploadMB, "max-upload-mb", defaultMaxUploadMB, "maximum upload size per request in MiB")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if showVersion {
		return Config{}, ErrVersionRequested
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}

	cfg.Mode = AccessMode(strings.ToLower(strings.TrimSpace(modeStr)))
	cfg.Host = strings.TrimSpace(hostOverride)
	cfg.TLSCert = strings.TrimSpace(cfg.TLSCert)
	cfg.TLSKey = strings.TrimSpace(cfg.TLSKey)
	cfg.MaxUploadBytes = maxUploadMB * bytesPerMiB

	return validate(cfg, euid)
}

func validate(cfg Config, euid int) (Config, error) {
	if euid == 0 && !cfg.AllowRoot {
		return Config{}, errors.New("refusing to run as root by default; run as a non-root user or pass --allow-root")
	}

	switch cfg.Mode {
	case ModeLocalhost:
		if cfg.Host == "" {
			cfg.Host = defaultHost
		} else if !isLoopbackHost(cfg.Host) {
			return Config{}, fmt.Errorf("localhost mode requires a loopback bind address, got %q", cfg.Host)
		}
	case ModeLAN, ModePublic:
		if cfg.Host == "" {
			cfg.Host = "0.0.0.0"
		}
	default:
		return Config{}, fmt.Errorf("invalid mode %q: must be localhost, lan, or public", cfg.Mode)
	}

	if cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("invalid port %d: must be between 1 and 65535", cfg.Port)
	}
	if cfg.MaxUploadBytes <= 0 {
		return Config{}, errors.New("max-upload-mb must be greater than 0")
	}

	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return Config{}, errors.New("both --tls-cert and --tls-key must be provided together")
	}
	if cfg.TLSEnabled() {
		if _, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey); err != nil {
			return Config{}, fmt.Errorf("load TLS certificate/key: %w", err)
		}
	}

	if cfg.Mode == ModePublic {
		if !cfg.TLSEnabled() {
			return Config{}, errors.New("public mode requires HTTPS (--tls-cert and --tls-key)")
		}
		if !cfg.AcknowledgePublic {
			return Config{}, errors.New("public mode requires explicit --acknowledge-public flag")
		}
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

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}
