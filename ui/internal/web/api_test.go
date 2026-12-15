package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPIValuesEmptyJSONBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/json")
	v, isJSON, err := apiValues(req)
	if err != nil || !isJSON || len(v.m) != 0 {
		t.Fatalf("v=%v isJSON=%v err=%v", v, isJSON, err)
	}
}

func TestAPIConfigFirstBoot(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.json")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/config", nil)
	apiConfigGet(cfg)(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"config_present":false`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAPIStatusFirstBoot(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.json")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	apiStatusHandler(cfg)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"config_present":false`, `"pools":["—"]`, `"ssh":true`} {
		if !strings.Contains(body, want) {
			t.Fatalf("%q absent de %s", want, body)
		}
	}
}

func TestValuesMounts(t *testing.T) {
	// Formulaire : une ligne par montage, ro par défaut, rw explicite.
	v := values{m: map[string]any{"mounts": "/mnt/tank/data:/data:ro\n/mnt/tank/backup:/backup:rw\n"}}
	out, err := v.Mounts("mounts")
	if err != nil || len(out) != 2 {
		t.Fatalf("mounts formulaire: %v %v", out, err)
	}
	if !out[0].ReadOnly || out[1].ReadOnly {
		t.Fatalf("options ro/rw mal lues: %+v", out)
	}
	if out[0].Source != "/mnt/tank/data" || out[0].Target != "/data" {
		t.Fatalf("montage mal lu: %+v", out[0])
	}
	// JSON : tableau d'objets.
	v = values{m: map[string]any{"mounts": []any{map[string]any{
		"source": "/mnt/tank/data", "target": "/data", "read_only": false,
	}}}}
	out, err = v.Mounts("mounts")
	if err != nil || len(out) != 1 || out[0].ReadOnly {
		t.Fatalf("mounts JSON: %v %v", out, err)
	}
}
