package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/auth"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func writeConfigWithPassword(t *testing.T, path, password string) *config.Config {
	t.Helper()
	hash, err := auth.Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.System.AdminPasswordHash = hash
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSessionStoreExpiry(t *testing.T) {
	store := newSessionStore(time.Minute)
	now := time.Now()
	store.now = func() time.Time { return now }
	token, expires, err := store.Create()
	if err != nil || token == "" || !expires.After(now) {
		t.Fatalf("token=%q expires=%v err=%v", token, expires, err)
	}
	if _, ok := store.Lookup(token); !ok {
		t.Fatal("la session doit être valide")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := store.Lookup(token); ok {
		t.Fatal("la session doit expirer")
	}
}

func TestRequireAuth(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	writeConfigWithPassword(t, cfg, "motdepasse123")
	sessions := newSessionStore(time.Hour)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := requireAuth(sessions, cfg, next)

	cases := []struct {
		name   string
		method string
		path   string
		cookie string
		code   int
		loc    string
	}{
		{"public login", http.MethodGet, "/login", "", http.StatusNoContent, ""},
		{"public session", http.MethodGet, "/api/v1/session", "", http.StatusNoContent, ""},
		{"ui protégée", http.MethodGet, "/storage", "", http.StatusFound, "/login?next=%2Fstorage"},
		{"api protégée", http.MethodGet, "/api/v1/status", "", http.StatusUnauthorized, ""},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.cookie != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: tc.cookie})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Fatalf("%s: code=%d body=%s", tc.name, rec.Code, rec.Body.String())
		}
		if tc.loc != "" && rec.Header().Get("Location") != tc.loc {
			t.Fatalf("%s: location=%q", tc.name, rec.Header().Get("Location"))
		}
	}

	token, _, err := sessions.Create()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/storage", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("session valide refusée: code=%d", rec.Code)
	}
}

func TestRequireAuthFirstBoot(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	sessions := newSessionStore(time.Hour)
	handler := requireAuth(sessions, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/storage", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/setup" {
		t.Fatalf("code=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestLoginFlow(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	writeConfigWithPassword(t, cfg, "motdepasse123")
	sessions := newSessionStore(time.Hour)
	limiter := newLoginLimiter()
	handler := loginSubmitHandler(cfg, sessions, limiter)

	form := url.Values{"password": {"mauvais"}, "next": {"/storage"}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("mauvais mot de passe: code=%d", rec.Code)
	}

	form.Set("password", "motdepasse123")
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/storage" {
		t.Fatalf("code=%d location=%q body=%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookie || cookies[0].Value == "" {
		t.Fatalf("cookie de session absent: %+v", cookies)
	}
	if _, ok := sessions.Lookup(cookies[0].Value); !ok {
		t.Fatal("session non enregistrée")
	}
}

func TestLoginRateLimit(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	writeConfigWithPassword(t, cfg, "motdepasse123")
	sessions := newSessionStore(time.Hour)
	limiter := newLoginLimiter()
	handler := loginSubmitHandler(cfg, sessions, limiter)

	for i := 0; i < 5; i++ {
		form := url.Values{"password": {"mauvais"}}
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "192.0.2.10:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
	}
	form := url.Values{"password": {"motdepasse123"}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.10:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAPILogin(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	writeConfigWithPassword(t, cfg, "motdepasse123")
	sessions := newSessionStore(time.Hour)
	handler := apiLoginHandler(cfg, sessions, newLoginLimiter())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/login",
		strings.NewReader(`{"password":"motdepasse123"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookie {
		t.Fatalf("cookie absent: %+v", cookies)
	}
}

func TestPasswordChange(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	c := writeConfigWithPassword(t, cfg, "ancienpass")
	sessions := newSessionStore(time.Hour)
	oldToken, _, err := sessions.Create()
	if err != nil {
		t.Fatal(err)
	}
	var saved *config.Config
	save := func(_ string, c *config.Config) error {
		saved = c
		return nil
	}
	handler := apiPasswordHandler(cfg, sessions, save)

	body := `{"current":"mauvais","password":"nouveaupass","confirm":"nouveaupass"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/password", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || saved != nil {
		t.Fatalf("mauvais mot de passe actuel: code=%d", rec.Code)
	}

	body = `{"current":"ancienpass","password":"nouveaupass","confirm":"nouveaupass"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/password", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if saved == nil || !auth.Verify(saved.System.AdminPasswordHash, "nouveaupass") {
		t.Fatal("nouveau hash non enregistré")
	}
	if _, ok := sessions.Lookup(oldToken); ok {
		t.Fatal("les anciennes sessions doivent être invalidées")
	}
	_ = c
}

func TestAPISetupRefusesExistingConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	writeConfigWithPassword(t, cfg, "motdepasse123")
	handler := apiSetup(cfg, newSessionStore(time.Hour))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/setup",
		strings.NewReader(`{"password":"autremotdepasse","confirm":"autremotdepasse"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSafeNext(t *testing.T) {
	cases := map[string]string{
		"":                     "/",
		"/storage":             "/storage",
		"//evil.example":       "/",
		"https://evil.example": "/",
		"/\\evil":              "/",
	}
	for in, want := range cases {
		if got := safeNext(in); got != want {
			t.Fatalf("safeNext(%q)=%q, want %q", in, got, want)
		}
	}
}
