package web

import (
	"net/http"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

const langCookie = "nas_lang"

func langFromRequest(r *http.Request) string {
	if c, err := r.Cookie(langCookie); err == nil {
		if v := strings.TrimSpace(c.Value); v != "" {
			return i18n.Normalize(v)
		}
	}
	return i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

func tr(r *http.Request, msgid string, args ...any) string {
	return i18n.Tf(langFromRequest(r), msgid, args...)
}

// langHandler stores the selected UI language in a long-lived cookie and
// redirects back to the referring page (or "/").
func langHandler(w http.ResponseWriter, r *http.Request) {
	lang := i18n.Normalize(r.PathValue("lang"))
	http.SetCookie(w, &http.Cookie{
		Name:     langCookie,
		Value:    lang,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		HttpOnly: false,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
	next := safeNext(r.URL.Query().Get("next"))
	if next == "" || next == "/" {
		if ref := r.Referer(); ref != "" {
			if u, err := r.URL.Parse(ref); err == nil && (u.Host == "" || strings.EqualFold(u.Host, r.Host)) {
				next = safeNext(u.RequestURI())
			}
		}
	}
	if next == "" {
		next = "/"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}
