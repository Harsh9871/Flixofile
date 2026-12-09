package config

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
	if cfg.Host != "127.0.0.1" {
		t.Errorf("Host = %q, want 127.0.0.1", cfg.Host)
	}
	if cfg.Port != 8765 {
		t.Errorf("Port = %d, want 8765", cfg.Port)
	}
	if cfg.Address() != "127.0.0.1:8765" {
		t.Errorf("Address() = %q, want 127.0.0.1:8765", cfg.Address())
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

func TestParseFlagsOverrides(t *testing.T) {
	tmpDir := t.TempDir()

	cfg, err := parseFlagsWith([]string{
		"--root", tmpDir,
		"--port", "9000",
		"--read-only",
		"--max-upload-mb", "25",
	}, 1000, io.Discard)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.RootDir != tmpDir {
		t.Errorf("RootDir = %q, want %q", cfg.RootDir, tmpDir)
	}
	if cfg.Port != 9000 {
		t.Errorf("Port = %d, want 9000", cfg.Port)
	}
	if !cfg.ReadOnly {
		t.Errorf("ReadOnly = false, want true")
	}
	if cfg.MaxUploadBytes != 25<<20 {
		t.Errorf("MaxUploadBytes = %d, want %d", cfg.MaxUploadBytes, 25<<20)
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
