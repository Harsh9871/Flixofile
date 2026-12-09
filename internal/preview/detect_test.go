package preview

import (
	"strings"
	"testing"
)

func TestInspectExtensionlessAndCodeTextFiles(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		sample   []byte
		wantKind Kind
		wantLang string
	}{
		{
			name:     "Dockerfile without extension",
			filename: "Dockerfile",
			sample:   []byte("FROM golang:1.25-alpine\nRUN apk add --no-cache git\n"),
			wantKind: KindText,
			wantLang: "dockerfile",
		},
		{
			name:     "Makefile without extension",
			filename: "Makefile",
			sample:   []byte("build:\n\tgo build ./cmd/flixofile\n"),
			wantKind: KindText,
			wantLang: "makefile",
		},
		{
			name:     "Extensionless shell script detected via shebang",
			filename: "deploy",
			sample:   []byte("#!/usr/bin/env bash\nset -euo pipefail\necho ok\n"),
			wantKind: KindText,
			wantLang: "shell",
		},
		{
			name:     "Arbitrary config file without known extension",
			filename: "custom.data",
			sample:   []byte("host=127.0.0.1\nport=8765\n"),
			wantKind: KindText,
			wantLang: "plaintext",
		},
		{
			name:     "Empty file treated as editable text",
			filename: "notes.md",
			sample:   nil,
			wantKind: KindText,
			wantLang: "markdown",
		},
		{
			name:     "YAML file",
			filename: "docker-compose.yml",
			sample:   []byte("services:\n  app:\n    image: alpine\n"),
			wantKind: KindText,
			wantLang: "yaml",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info := Inspect(tc.filename, tc.sample)
			if info.Kind != tc.wantKind {
				t.Errorf("Kind = %q, want %q", info.Kind, tc.wantKind)
			}
			if info.Language != tc.wantLang {
				t.Errorf("Language = %q, want %q", info.Language, tc.wantLang)
			}
		})
	}
}

func TestInspectBinaryImageAndPDF(t *testing.T) {
	// PNG header disguised with .txt extension must be detected by content, not extension.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, '\r', 'I', 'H', 'D', 'R'}
	if info := Inspect("fake.txt", pngBytes); info.Kind != KindImage {
		t.Errorf("fake.txt with PNG bytes Kind = %q, want image", info.Kind)
	}

	// PDF header disguised with .log extension.
	if info := Inspect("report.log", []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")); info.Kind != KindPDF {
		t.Errorf("PDF bytes Kind = %q, want pdf", info.Kind)
	}

	// ELF binary disguised as README.md.
	elf := []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00, 0x00, 0x00}
	if info := Inspect("README.md", elf); info.Kind != KindBinary {
		t.Errorf("ELF bytes Kind = %q, want binary", info.Kind)
	}
}

func TestPartialUTF8TailInSample(t *testing.T) {
	// Split a 3-byte UTF-8 rune ("€" = E2 82 AC) after the first byte.
	sample := append([]byte(strings.Repeat("a", 500)), 0xE2)
	if !IsTextContent(sample, true) {
		t.Errorf("expected split UTF-8 tail to be accepted for prefix sample")
	}
	if IsTextContent(sample, false) {
		t.Errorf("expected split UTF-8 tail to be rejected when full validation is requested")
	}
}
