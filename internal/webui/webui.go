// Package webui embeds the compiled Angular production assets into the Flixofile binary.
package webui

import (
	"embed"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embeddedFS embed.FS

// Handler returns an http.Handler serving the embedded Angular SPA,
// or a helpful fallback page if the frontend bundle has not been built yet.
func Handler() http.Handler {
	sub, err := fs.Sub(embeddedFS, "dist")
	if err != nil {
		return fallbackHandler()
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return fallbackHandler()
	}

	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			serveIndex(w, r, sub)
			return
		}
		if path.Base(cleanPath) == ".gitkeep" {
			http.NotFound(w, r)
			return
		}

		info, err := fs.Stat(sub, cleanPath)
		if err == nil && !info.IsDir() {
			if cleanPath == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			} else if strings.HasPrefix(cleanPath, "assets/monaco/") || isHashedRootAsset(cleanPath) {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Return 404 for missing static asset paths instead of masking them with index.html.
		if path.Ext(cleanPath) != "" {
			http.NotFound(w, r)
			return
		}

		serveIndex(w, r, sub)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, sub fs.FS) {
	f, err := sub.Open("index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		http.Error(w, "failed to read embedded index", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", info.ModTime(), rs)
}

func isHashedRootAsset(p string) bool {
	if strings.Contains(p, "/") {
		return false
	}
	return strings.HasPrefix(p, "main-") || strings.HasPrefix(p, "styles-") || strings.HasPrefix(p, "chunk-")
}

func fallbackHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Flixofile</title></head>
<body>
  <h1>Flixofile</h1>
  <p>Frontend bundle not embedded in this dev build. Run <code>make build</code> or start Angular dev server in <code>web/</code>.</p>
</body>
</html>`)
	})
}
