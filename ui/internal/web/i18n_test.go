package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTemplateRendersSelectedLanguage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cookie  string
		accept  string
		want    string
		notWant string
		lang    string
	}{
		{"english-cookie", "en", "fr-FR", "Sign in", "Se connecter", `lang="en"`},
		{"french-cookie", "fr", "en-US", "Se connecter", "Sign in", `lang="fr"`},
		{"accept-french", "", "fr-FR,fr;q=0.9", "Se connecter", "Sign in", `lang="fr"`},
		{"default-english", "", "de-DE", "Sign in", "Se connecter", `lang="en"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/login", nil)
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: langCookie, Value: tc.cookie})
			}
			if tc.accept != "" {
				req.Header.Set("Accept-Language", tc.accept)
			}
			rec := httptest.NewRecorder()
			render(rec, req, "login.html", struct {
				Error string
				Next  string
			}{})
			body := rec.Body.String()
			if !strings.Contains(body, tc.want) || strings.Contains(body, tc.notWant) || !strings.Contains(body, tc.lang) {
				t.Fatalf("lang=%s body missing %q or contains %q or missing %q: %.300s", tc.cookie, tc.want, tc.notWant, tc.lang, body)
			}
		})
	}
}

func TestLanguageCookieHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/lang/fr", nil)
	req.Header.Set("Referer", "https://example.com/shares/nfs")
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /lang/{lang}", langHandler)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("code=%d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/shares/nfs" {
		t.Fatalf("redirect=%q", loc)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != langCookie || cookies[0].Value != "fr" {
		t.Fatalf("cookies=%+v", cookies)
	}
}

func TestDynamicMessagesAreLocalized(t *testing.T) {
	// Go handlers build French source messages; templates translate them through t.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: langCookie, Value: "en"})
	if got := tr(req, "Configuration Bastille enregistrée."); got != "Bastille configuration saved." {
		t.Fatalf("tr(en) = %q", got)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.AddCookie(&http.Cookie{Name: langCookie, Value: "fr"})
	if got := tr(req2, "Configuration Bastille enregistrée."); got != "Configuration Bastille enregistrée." {
		t.Fatalf("tr(fr) = %q", got)
	}
}
