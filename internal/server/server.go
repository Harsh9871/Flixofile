// Package server implements Flixofile's HTTP API, authentication endpoints, and lifecycle management.
package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/Harsh9871/Flixofile/internal/auth"
	"github.com/Harsh9871/Flixofile/internal/config"
	"github.com/Harsh9871/Flixofile/internal/fs"
)

const maxLoginBodyBytes = 4096

// Server serves the Flixofile HTTP API and web interface.
type Server struct {
	cfg        config.Config
	store      *fs.Store
	auth       *auth.Manager
	httpServer *http.Server
}

// New constructs a Server wired to cfg, store, and authManager.
func New(cfg config.Config, store *fs.Store, authManager *auth.Manager) *Server {
	s := &Server{
		cfg:   cfg,
		store: store,
		auth:  authManager,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.requireAuth(s.handleLogout))
	mux.HandleFunc("GET /api/auth/session", s.handleSession)
	mux.HandleFunc("GET /api/fs/list", s.requireAuth(s.handleList))
	mux.HandleFunc("GET /api/fs/search", s.requireAuth(s.handleSearch))
	mux.HandleFunc("GET /api/fs/file", s.requireAuth(s.handleGetFile))
	mux.HandleFunc("PUT /api/fs/file", s.requireAuth(s.handleSaveFile))
	mux.HandleFunc("GET /api/fs/download", s.requireAuth(s.handleDownload))
	mux.HandleFunc("GET /api/fs/raw", s.requireAuth(s.handleRawPreview))
	mux.HandleFunc("POST /api/fs/create", s.requireAuth(s.handleCreate))
	mux.HandleFunc("POST /api/fs/rename", s.requireAuth(s.handleRename))
	mux.HandleFunc("DELETE /api/fs/delete", s.requireAuth(s.handleDelete))
	mux.HandleFunc("POST /api/fs/upload", s.requireAuth(s.handleUpload))
	mux.HandleFunc("GET /", s.handleRoot)

	var tlsCfg *tls.Config
	if cfg.TLSEnabled() {
		tlsCfg = &tls.Config{
			MinVersion: tls.VersionTLS12,
		}
	}

	s.httpServer = &http.Server{
		Addr:              cfg.Address(),
		Handler:           s.withSecurityHeaders(s.withAccessPolicy(mux)),
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// Keep default logger quiet about unexpected client disconnects; never log credentials.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	return s
}

// Handler returns the root HTTP handler (useful for httptest without binding a TCP port).
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}

// ListenAndServe binds the TCP listener and serves until ctx is cancelled or a fatal error occurs.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Address())
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.cfg.Address(), err)
	}

	errCh := make(chan error, 1)
	go func() {
		var serveErr error
		if s.cfg.TLSEnabled() {
			serveErr = s.httpServer.ServeTLS(ln, s.cfg.TLSCert, s.cfg.TLSKey)
		} else {
			serveErr = s.httpServer.Serve(ln)
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		s.auth.RevokeAll()
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := s.httpServer.Shutdown(shutdownCtx)
		s.auth.RevokeAll()
		<-errCh
		return err
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(w, http.StatusForbidden, "cross-site login is not permitted")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
	var req loginRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON login payload")
		return
	}

	sess, err := s.auth.Authenticate(clientIP(r.RemoteAddr), req.Username, req.Password)
	if err != nil {
		var rlErr *auth.RateLimitError
		if errors.As(err, &rlErr) {
			secs := int(rlErr.RetryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, http.StatusTooManyRequests, rlErr.Error())
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sess.ID,
		Path:     "/",
		Expires:  sess.ExpiresAt,
		HttpOnly: true,
		Secure:   r.TLS != nil || s.cfg.TLSEnabled(),
		SameSite: http.SameSiteStrictMode,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrfToken":     sess.CSRFToken,
		"expiresAt":     sess.ExpiresAt,
		"readOnly":      s.store.ReadOnly(),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if sess, ok := sessionFromContext(r.Context()); ok {
		s.auth.RevokeSession(sess.ID)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   r.TLS != nil || s.cfg.TLSEnabled(),
		SameSite: http.SameSiteStrictMode,
	})

	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.currentSession(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated": false,
			"readOnly":      s.store.ReadOnly(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrfToken":     sess.CSRFToken,
		"expiresAt":     sess.ExpiresAt,
		"readOnly":      s.store.ReadOnly(),
	})
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	relPath := r.URL.Query().Get("path")
	entries, err := s.store.List(relPath)
	if err != nil {
		writeFSError(w, err)
		return
	}

	if relPath == "" {
		relPath = "."
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":     relPath,
		"readOnly": s.store.ReadOnly(),
		"entries":  entries,
	})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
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
  <p>HTTP API and authentication are running. The Angular web UI will be attached in Step 4.</p>
</body>
</html>`)
}

func writeFSError(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxBytesErr), errors.Is(err, fs.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "content exceeds maximum allowed size")
	case errors.Is(err, fs.ErrInvalidPath), errors.Is(err, fs.ErrIsDir), errors.Is(err, fs.ErrRootProtected):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, fs.ErrReadOnly), errors.Is(err, fs.ErrSpecialFile):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusNotFound, "path not found")
	case errors.Is(err, fs.ErrAlreadyExists):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "filesystem operation failed")
	}
}
