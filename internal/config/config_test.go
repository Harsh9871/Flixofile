package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestCertPair(t *testing.T, dir string) (string, string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}

func TestParseFlagsDefaults(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd() failed: %v", err)
	}

	cfg, err := parseFlagsWith(nil, 1000, io.Discard)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.RootDir != cwd {
		t.Errorf("RootDir = %q, want %q", cfg.RootDir, cwd)
	}
	if cfg.Mode != ModeLocalhost {
		t.Errorf("Mode = %q, want localhost", cfg.Mode)
	}
	if cfg.Host != "127.0.0.1" {
		t.Errorf("Host = %q, want 127.0.0.1", cfg.Host)
	}
	if cfg.Port != 8765 {
		t.Errorf("Port = %d, want 8765", cfg.Port)
	}
	if cfg.URL() != "http://127.0.0.1:8765" {
		t.Errorf("URL() = %q, want http://127.0.0.1:8765", cfg.URL())
	}
	if cfg.ReadOnly {
		t.Errorf("ReadOnly = true, want false")
	}
	if cfg.RotationInterval != 60*time.Second {
		t.Errorf("RotationInterval = %v, want 60s", cfg.RotationInterval)
	}
	if cfg.MaxUploadBytes != 100<<20 {
		t.Errorf("MaxUploadBytes = %d, want %d", cfg.MaxUploadBytes, 100<<20)
	}
}

func TestAccessModesAndTLS(t *testing.T) {
	tmpDir := t.TempDir()
	certPath, keyPath := writeTestCertPair(t, tmpDir)

	lanCfg, err := parseFlagsWith([]string{"--mode", "lan", "--port", "9000"}, 1000, io.Discard)
	if err != nil {
		t.Fatalf("lan mode failed: %v", err)
	}
	if lanCfg.Host != "0.0.0.0" || lanCfg.Mode != ModeLAN {
		t.Errorf("unexpected lan config: %+v", lanCfg)
	}

	// Public mode without TLS or acknowledgement must be rejected.
	if _, err := parseFlagsWith([]string{"--mode", "public"}, 1000, io.Discard); err == nil {
		t.Errorf("expected public mode without TLS to fail")
	}
	if _, err := parseFlagsWith([]string{"--mode", "public", "--tls-cert", certPath, "--tls-key", keyPath}, 1000, io.Discard); err == nil {
		t.Errorf("expected public mode without --acknowledge-public to fail")
	}

	pubCfg, err := parseFlagsWith([]string{
		"--mode", "public",
		"--tls-cert", certPath,
		"--tls-key", keyPath,
		"--acknowledge-public",
	}, 1000, io.Discard)
	if err != nil {
		t.Fatalf("valid public mode failed: %v", err)
	}
	if !pubCfg.TLSEnabled() || pubCfg.URL() != "https://0.0.0.0:8765" {
		t.Errorf("unexpected public config: %+v", pubCfg)
	}
}

func TestParseFlagsValidationErrors(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "not-a-dir.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	tests := []struct {
		name string
		args []string
		euid int
	}{
		{name: "root user blocked by default", args: nil, euid: 0},
		{name: "invalid mode", args: []string{"--mode", "internet"}, euid: 1000},
		{name: "localhost mode non-loopback host", args: []string{"--mode", "localhost", "--host", "0.0.0.0"}, euid: 1000},
		{name: "partial TLS flags", args: []string{"--tls-cert", filePath}, euid: 1000},
		{name: "port zero", args: []string{"--port", "0"}, euid: 1000},
		{name: "port too high", args: []string{"--port", "70000"}, euid: 1000},
		{name: "missing root directory", args: []string{"--root", filepath.Join(tmpDir, "missing")}, euid: 1000},
		{name: "root path is a file", args: []string{"--root", filePath}, euid: 1000},
		{name: "non-positive upload limit", args: []string{"--max-upload-mb", "0"}, euid: 1000},
		{name: "unexpected positional arg", args: []string{"extra"}, euid: 1000},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseFlagsWith(tc.args, tc.euid, io.Discard); err == nil {
				t.Fatalf("expected error, got nil")
			}
		})
	}
}

func TestAllowRootOverride(t *testing.T) {
	cfg, err := parseFlagsWith([]string{"--allow-root"}, 0, io.Discard)
	if err != nil {
		t.Fatalf("expected --allow-root to succeed for euid 0, got: %v", err)
	}
	if !cfg.AllowRoot {
		t.Errorf("AllowRoot = false, want true")
	}
}

func TestVersionFlag(t *testing.T) {
	if _, err := parseFlagsWith([]string{"--version"}, 1000, io.Discard); !errors.Is(err, ErrVersionRequested) {
		t.Errorf("--version err = %v, want ErrVersionRequested", err)
	}
}
