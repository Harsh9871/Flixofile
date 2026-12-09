package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlerBlocksGitkeepAndUnknownAsset(t *testing.T) {
	h := Handler()

	req := httptest.NewRequest(http.MethodGet, "/.gitkeep", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("/.gitkeep status = %d, want 404", rec.Code)
	}

	missingAsset := httptest.NewRequest(http.MethodGet, "/missing.js", nil)
	missingRec := httptest.NewRecorder()
	h.ServeHTTP(missingRec, missingAsset)
	if missingRec.Code != http.StatusNotFound {
		t.Errorf("/missing.js status = %d, want 404", missingRec.Code)
	}
}
