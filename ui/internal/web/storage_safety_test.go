package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func testStorageMux(t *testing.T) (*http.ServeMux, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("NAS_AUDIT_LOG", filepath.Join(dir, "audit.log"))
	cfg := filepath.Join(dir, "config.json")
	mux := http.NewServeMux()
	registerZFSAPI(mux, cfg)
	return mux, cfg
}

func TestPoolCreateRequiresConfirmation(t *testing.T) {
	mux, _ := testStorageMux(t)
	body := `{"name":"tank","vdevs":[{"type":"stripe","disks":["da1"]}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pools/create", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestDestructiveToolRequiresConfirmation(t *testing.T) {
	mux, _ := testStorageMux(t)
	body := `{"action":"export"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pools/tank/tools", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestExecuteRequiresToken(t *testing.T) {
	mux, _ := testStorageMux(t)
	body := `{"confirmation":"tank","confirm":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/storage/execute", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestUnknownConfirmationKind(t *testing.T) {
	mux, _ := testStorageMux(t)
	body := `{"kind":"drop_everything","name":"tank"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/storage/preview", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}
