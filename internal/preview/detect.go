// Package preview inspects file contents to classify file types and syntax languages safely.
package preview

import (
	"bytes"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind describes how a file should be handled by the browser UI.
type Kind string

const (
	KindText   Kind = "text"
	KindImage  Kind = "image"
	KindPDF    Kind = "pdf"
	KindBinary Kind = "binary"
)

// Info describes the content-derived classification for a file.
type Info struct {
	Kind     Kind   `json:"kind"`
	MimeType string `json:"mimeType"`
	Language string `json:"language,omitempty"`
}

// Inspect classifies a file primarily by inspecting its byte content, using filename/shebang for syntax hints.
func Inspect(filename string, sample []byte) Info {
	if len(sample) == 0 {
		return Info{
			Kind:     KindText,
			MimeType: "text/plain; charset=utf-8",
			Language: detectLanguage(filename, nil),
		}
	}

	if bytes.HasPrefix(sample, []byte("%PDF-")) {
		return Info{Kind: KindPDF, MimeType: "application/pdf"}
	}

	mimeType := http.DetectContentType(sample)
	if isImageMime(mimeType) {
		return Info{Kind: KindImage, MimeType: mimeType}
	}

	if IsTextContent(sample, true) {
		return Info{
			Kind:     KindText,
			MimeType: "text/plain; charset=utf-8",
			Language: detectLanguage(filename, sample),
		}
	}

	return Info{
		Kind:     KindBinary,
		MimeType: "application/octet-stream",
	}
}

// IsTextContent reports whether data looks like valid readable UTF-8 text without NUL or binary control bytes.
// When allowPartialTail is true, up to 3 trailing bytes of an incomplete UTF-8 sequence are ignored (for prefix samples).
func IsTextContent(data []byte, allowPartialTail bool) bool {
	if bytes.IndexByte(data, 0) >= 0 {
		return false
	}

	check := data
	if allowPartialTail {
		check = trimIncompleteUTF8Tail(data)
	}
	if !utf8.Valid(check) {
		return false
	}

	for len(check) > 0 {
		r, size := utf8.DecodeRune(check)
		check = check[size:]
		if r == utf8.RuneError && size == 1 {
			return false
		}
		if unicode.IsControl(r) && !isAllowedControl(r) {
			return false
		}
	}
	return true
}

func isAllowedControl(r rune) bool {
	switch r {
	case '\t', '\n', '\r', '\f', '\b':
		return true
	default:
		return false
	}
}

func trimIncompleteUTF8Tail(data []byte) []byte {
	n := len(data)
	// A UTF-8 rune is at most 4 bytes; scan back up to 3 continuation bytes (10xxxxxx).
	limit := min(3, n)
	for i := 1; i <= limit; i++ {
		b := data[n-i]
		if b < 0x80 {
			return data
		}
		if b >= 0xC0 {
			if utf8.FullRune(data[n-i:]) {
				return data
			}
			return data[:n-i]
		}
	}
	return data
}

func isImageMime(mimeType string) bool {
	switch {
	case strings.HasPrefix(mimeType, "image/png"),
		strings.HasPrefix(mimeType, "image/jpeg"),
		strings.HasPrefix(mimeType, "image/gif"),
		strings.HasPrefix(mimeType, "image/webp"),
		strings.HasPrefix(mimeType, "image/bmp"),
		strings.HasPrefix(mimeType, "image/x-icon"),
		strings.HasPrefix(mimeType, "image/avif"):
		return true
	default:
		return false
	}
}

func detectLanguage(filename string, sample []byte) string {
	base := strings.ToLower(path.Base(filename))

	switch base {
	case "dockerfile", "containerfile":
		return "dockerfile"
	case "makefile", "gnumakefile":
		return "makefile"
	case ".bashrc", ".bash_profile", ".zshrc", ".zprofile", ".profile":
		return "shell"
	case ".gitignore", ".dockerignore", ".env":
		return "ini"
	}

	ext := strings.ToLower(path.Ext(base))
	if lang, ok := extLanguageMap[ext]; ok {
		return lang
	}

	if strings.HasPrefix(base, "dockerfile.") {
		return "dockerfile"
	}
	if strings.HasPrefix(base, ".env.") {
		return "ini"
	}

	if lang := detectShebang(sample); lang != "" {
		return lang
	}
	return "plaintext"
}

func detectShebang(sample []byte) string {
	if !bytes.HasPrefix(sample, []byte("#!")) {
		return ""
	}
	lineEnd := bytes.IndexByte(sample, '\n')
	if lineEnd < 0 {
		lineEnd = len(sample)
	}
	firstLine := strings.ToLower(string(sample[:lineEnd]))
	switch {
	case strings.Contains(firstLine, "python"):
		return "python"
	case strings.Contains(firstLine, "node"):
		return "javascript"
	case strings.Contains(firstLine, "bash"), strings.Contains(firstLine, "/sh"), strings.Contains(firstLine, "zsh"):
		return "shell"
	default:
		return ""
	}
}

var extLanguageMap = map[string]string{
	".go":         "go",
	".ts":         "typescript",
	".tsx":        "typescript",
	".js":         "javascript",
	".jsx":        "javascript",
	".mjs":        "javascript",
	".cjs":        "javascript",
	".json":       "json",
	".jsonc":      "json",
	".yaml":       "yaml",
	".yml":        "yaml",
	".md":         "markdown",
	".markdown":   "markdown",
	".html":       "html",
	".htm":        "html",
	".svg":        "xml",
	".xml":        "xml",
	".css":        "css",
	".scss":       "scss",
	".less":       "less",
	".sh":         "shell",
	".bash":       "shell",
	".zsh":        "shell",
	".py":         "python",
	".rs":         "rust",
	".java":       "java",
	".c":          "c",
	".h":          "c",
	".cpp":        "cpp",
	".hpp":        "cpp",
	".sql":        "sql",
	".rb":         "ruby",
	".php":        "php",
	".ini":        "ini",
	".conf":       "ini",
	".cfg":        "ini",
	".toml":       "ini",
	".dockerfile": "dockerfile",
	".log":        "plaintext",
	".txt":        "plaintext",
}
