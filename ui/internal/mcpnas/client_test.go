package mcpnas

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestClientLoginAndGet(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		http.SetCookie(w, &http.Cookie{Name: "nas_session", Value: "ok", Path: "/"})
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	mux.HandleFunc("/api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("nas_session"); err != nil || c.Value != "ok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"session absente"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"hostname":"nas-test","config_present":true}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, err := NewClient(srv.URL, "motdepasse", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	out, err := c.Get(context.Background(), "/status")
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if m["hostname"] != "nas-test" {
		t.Fatalf("réponse inattendue: %#v", out)
	}
}

func TestClientReloginOn401(t *testing.T) {
	var logins atomic.Int32
	var statusCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		logins.Add(1)
		http.SetCookie(w, &http.Cookie{Name: "nas_session", Value: "ok", Path: "/"})
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	mux.HandleFunc("/api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		statusCalls.Add(1)
		if c, err := r.Cookie("nas_session"); err != nil || c.Value != "ok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"expirée"}`)
			return
		}
		_, _ = io.WriteString(w, `{"hostname":"nas"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, err := NewClient(srv.URL, "motdepasse", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(context.Background(), "/status"); err != nil {
		t.Fatal(err)
	}
	if logins.Load() != 1 || statusCalls.Load() != 2 {
		t.Fatalf("logins=%d status=%d", logins.Load(), statusCalls.Load())
	}
}

func TestRedactSecrets(t *testing.T) {
	in := map[string]any{
		"system": map[string]any{"admin_password_hash": "$6$secret", "hostname": "nas"},
		"accounts": map[string]any{"users": []any{
			map[string]any{"name": "alice", "password_hash": "$6$user", "smb": true},
		}},
		"services": map[string]any{"smb": map[string]any{"secret": "x", "netbios_name": "NAS"}},
	}
	out := redactSecrets(in).(map[string]any)
	sys := out["system"].(map[string]any)
	if sys["admin_password_hash"] != redacted || sys["hostname"] != "nas" {
		t.Fatalf("system mal masqué: %#v", sys)
	}
	user := out["accounts"].(map[string]any)["users"].([]any)[0].(map[string]any)
	if user["password_hash"] != redacted || user["name"] != "alice" {
		t.Fatalf("user mal masqué: %#v", user)
	}
	smb := out["services"].(map[string]any)["smb"].(map[string]any)
	if smb["secret"] != redacted || smb["netbios_name"] != "NAS" {
		t.Fatalf("smb mal masqué: %#v", smb)
	}
}

func TestScrubSecretLines(t *testing.T) {
	in := "endpoint=http://nas:3900\nSecret key: abc\nKey ID: GK123\npassword: x\n"
	out := scrubSecretLines(in)
	if !strings.Contains(out, "endpoint=http://nas:3900") || !strings.Contains(out, "Key ID: GK123") {
		t.Fatalf("lignes non secrètes perdues:\n%s", out)
	}
	if strings.Contains(out, "Secret key: abc") || strings.Contains(out, "password: x") {
		t.Fatalf("secrets non masqués:\n%s", out)
	}
}
