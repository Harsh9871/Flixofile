package server

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Harsh9871/Flixofile/internal/auth"
	"github.com/Harsh9871/Flixofile/internal/config"
	"github.com/Harsh9871/Flixofile/internal/fs"
)

func newTestServer(t *testing.T) (*Server, auth.Credentials, string) {
	t.Helper()
	rootDir := t.TempDir()
	store, err := fs.Open(rootDir, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	authMgr, creds, err := auth.NewManager(30 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		RootDir:          rootDir,
		Host:             "127.0.0.1",
		Port:             8765,
		RotationInterval: 60 * time.Second,
		SessionTTL:       30 * time.Minute,
		MaxUploadBytes:   100 << 20,
	}

	return New(cfg, store, authMgr), creds, rootDir
}

func doJSONLogin(t *testing.T, handler http.Handler, creds auth.Credentials, useTLS bool) (*http.Cookie, string, *httptest.ResponseRecorder) {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"username": creds.Username,
		"password": creds.Password,
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	if useTLS {
		req.TLS = &tls.ConnectionState{}
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		return nil, "", rec
	}

	var resp struct {
		Authenticated bool   `json:"authenticated"`
		CSRFToken     string `json:"csrfToken"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}

	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessionCookie = c
		}
	}
	return sessionCookie, resp.CSRFToken, rec
}

func TestAuthFlowSessionSurvivesRotationAndCSRF(t *testing.T) {
	srv, creds1, rootDir := newTestServer(t)
	if err := os.WriteFile(filepath.Join(rootDir, "hello.txt"), []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated request to protected endpoint must fail with 401.
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/fs/list", nil)
	unauthRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/fs/list status = %d, want 401", unauthRec.Code)
	}
	if unauthRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("missing nosniff header")
	}
	if unauthRec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("missing no-store header on API route")
	}

	// Login succeeds and issues HttpOnly + SameSite=Strict cookie.
	cookie, csrfToken, rec := doJSONLogin(t, srv.Handler(), creds1, false)
	if rec.Code != http.StatusOK || cookie == nil || csrfToken == "" {
		t.Fatalf("login failed: status=%d cookie=%v csrf=%q", rec.Code, cookie, csrfToken)
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("unexpected cookie attributes: HttpOnly=%v SameSite=%v", cookie.HttpOnly, cookie.SameSite)
	}

	// Rotate credentials; existing session cookie must remain valid.
	creds2, err := srv.auth.Rotate()
	if err != nil {
		t.Fatal(err)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/fs/list", nil)
	listReq.AddCookie(cookie)
	listRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("authenticated /api/fs/list after rotation status = %d, want 200", listRec.Code)
	}

	// Logout without CSRF token must be rejected with 403.
	badLogout := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	badLogout.AddCookie(cookie)
	badLogoutRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badLogoutRec, badLogout)
	if badLogoutRec.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF status = %d, want 403", badLogoutRec.Code)
	}

	// Logout with valid CSRF token succeeds and invalidates the session.
	goodLogout := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	goodLogout.AddCookie(cookie)
	goodLogout.Header.Set("X-CSRF-Token", csrfToken)
	goodLogoutRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(goodLogoutRec, goodLogout)
	if goodLogoutRec.Code != http.StatusOK {
		t.Fatalf("logout with CSRF status = %d, want 200", goodLogoutRec.Code)
	}

	afterLogoutReq := httptest.NewRequest(http.MethodGet, "/api/fs/list", nil)
	afterLogoutReq.AddCookie(cookie)
	afterLogoutRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(afterLogoutRec, afterLogoutReq)
	if afterLogoutRec.Code != http.StatusUnauthorized {
		t.Fatalf("list after logout status = %d, want 401", afterLogoutRec.Code)
	}

	// Old credentials must fail, new credentials must succeed.
	if _, _, oldRec := doJSONLogin(t, srv.Handler(), creds1, false); oldRec.Code != http.StatusUnauthorized {
		t.Errorf("login with old creds status = %d, want 401", oldRec.Code)
	}
	if _, _, newRec := doJSONLogin(t, srv.Handler(), creds2, true); newRec.Code != http.StatusOK {
		t.Errorf("login with rotated creds status = %d, want 200", newRec.Code)
	} else {
		var secureFound bool
		for _, c := range newRec.Result().Cookies() {
			if c.Name == sessionCookieName && c.Secure {
				secureFound = true
			}
		}
		if !secureFound {
			t.Errorf("expected Secure cookie flag when request uses TLS")
		}
	}
}

func TestLoginRateLimitReturns429(t *testing.T) {
	srv, creds, _ := newTestServer(t)

	badCreds := auth.Credentials{Username: creds.Username, Password: "wrong"}
	for i := 0; i < 5; i++ {
		_, _, rec := doJSONLogin(t, srv.Handler(), badCreds, false)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}

	_, _, blockedRec := doJSONLogin(t, srv.Handler(), creds, false)
	if blockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("blocked attempt status = %d, want 429", blockedRec.Code)
	}
	if blockedRec.Header().Get("Retry-After") == "" {
		t.Errorf("expected Retry-After header on 429 response")
	}
}

func TestGetAndSaveTextFileWithContentDetection(t *testing.T) {
	srv, creds, rootDir := newTestServer(t)
	if err := os.WriteFile(filepath.Join(rootDir, "Dockerfile"), []byte("FROM alpine:3.20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "binary.txt"), []byte{0x00, 0x01, 0x02, 0x03}, 0o644); err != nil {
		t.Fatal(err)
	}

	cookie, csrfToken, _ := doJSONLogin(t, srv.Handler(), creds, false)

	// Extensionless Dockerfile is detected as text with dockerfile language.
	getReq := httptest.NewRequest(http.MethodGet, "/api/fs/file?path=Dockerfile", nil)
	getReq.AddCookie(cookie)
	getRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET Dockerfile status = %d, want 200", getRec.Code)
	}

	var fileResp struct {
		Kind     string `json:"kind"`
		Language string `json:"language"`
		Content  string `json:"content"`
		Editable bool   `json:"editable"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &fileResp); err != nil {
		t.Fatal(err)
	}
	if fileResp.Kind != "text" || fileResp.Language != "dockerfile" || !fileResp.Editable || fileResp.Content != "FROM alpine:3.20\n" {
		t.Fatalf("unexpected Dockerfile response: %+v", fileResp)
	}

	// Binary disguised as .txt must not be returned as editable text.
	binReq := httptest.NewRequest(http.MethodGet, "/api/fs/file?path=binary.txt", nil)
	binReq.AddCookie(cookie)
	binRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(binRec, binReq)
	if binRec.Code != http.StatusOK {
		t.Fatalf("GET binary.txt status = %d, want 200", binRec.Code)
	}
	var binResp struct {
		Kind     string `json:"kind"`
		Editable bool   `json:"editable"`
	}
	if err := json.Unmarshal(binRec.Body.Bytes(), &binResp); err != nil {
		t.Fatal(err)
	}
	if binResp.Kind != "binary" || binResp.Editable {
		t.Fatalf("expected binary non-editable classification, got %+v", binResp)
	}

	// PUT without CSRF fails with 403; PUT with CSRF saves atomically.
	payload := []byte(`{"path":"Dockerfile","content":"FROM alpine:3.21\n"}`)
	noCSRF := httptest.NewRequest(http.MethodPut, "/api/fs/file", bytes.NewReader(payload))
	noCSRF.AddCookie(cookie)
	noCSRFRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(noCSRFRec, noCSRF)
	if noCSRFRec.Code != http.StatusForbidden {
		t.Fatalf("PUT without CSRF status = %d, want 403", noCSRFRec.Code)
	}

	saveReq := httptest.NewRequest(http.MethodPut, "/api/fs/file", bytes.NewReader(payload))
	saveReq.AddCookie(cookie)
	saveReq.Header.Set("X-CSRF-Token", csrfToken)
	saveRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(saveRec, saveReq)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("PUT with CSRF status = %d, want 200: %s", saveRec.Code, saveRec.Body.String())
	}

	updated, err := os.ReadFile(filepath.Join(rootDir, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if string(updated) != "FROM alpine:3.21\n" {
		t.Errorf("saved content = %q, want updated Dockerfile", string(updated))
	}
}

