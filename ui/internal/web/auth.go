package web

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/auth"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

const (
	sessionCookie = "nas_session"
	sessionTTL    = 12 * time.Hour
)

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]time.Time
	ttl      time.Duration
	now      func() time.Time
	max      int
}

func newSessionStore(ttl time.Duration) *sessionStore {
	return &sessionStore{sessions: map[string]time.Time{}, ttl: ttl, now: time.Now, max: 256}
}

func (s *sessionStore) purgeLocked(now time.Time) {
	for token, expires := range s.sessions {
		if !now.Before(expires) {
			delete(s.sessions, token)
		}
	}
}

// Create émet un jeton de session aléatoire. Les sessions vivent en mémoire :
// un redémarrage de l'UI déconnecte tout le monde, ce qui est acceptable.
func (s *sessionStore) Create() (string, time.Time, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}, i18n.Errorf("jeton de session: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.purgeLocked(now)
	if len(s.sessions) >= s.max {
		var oldest string
		var oldestTime time.Time
		for t, expires := range s.sessions {
			if oldest == "" || expires.Before(oldestTime) {
				oldest, oldestTime = t, expires
			}
		}
		delete(s.sessions, oldest)
	}
	expires := now.Add(s.ttl)
	s.sessions[token] = expires
	return token, expires, nil
}

func (s *sessionStore) Lookup(token string) (time.Time, bool) {
	if token == "" {
		return time.Time{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	expires, ok := s.sessions[token]
	if !ok {
		return time.Time{}, false
	}
	if !s.now().Before(expires) {
		delete(s.sessions, token)
		return time.Time{}, false
	}
	return expires, true
}

func (s *sessionStore) Destroy(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
}

func (s *sessionStore) DestroyAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = map[string]time.Time{}
}

type loginAttempt struct {
	failures     int
	last         time.Time
	blockedUntil time.Time
}

type loginLimiter struct {
	mu          sync.Mutex
	attempts    map[string]*loginAttempt
	now         func() time.Time
	maxFailures int
	blockFor    time.Duration
	resetAfter  time.Duration
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{
		attempts:    map[string]*loginAttempt{},
		now:         time.Now,
		maxFailures: 5,
		blockFor:    30 * time.Second,
		resetAfter:  10 * time.Minute,
	}
}

func (l *loginLimiter) pruneLocked(now time.Time) {
	if len(l.attempts) < 1024 {
		return
	}
	for ip, a := range l.attempts {
		if now.Sub(a.last) > l.resetAfter && now.After(a.blockedUntil) {
			delete(l.attempts, ip)
		}
	}
}

func (l *loginLimiter) Allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.pruneLocked(now)
	a, ok := l.attempts[ip]
	if !ok {
		return true
	}
	return !now.Before(a.blockedUntil)
}

func (l *loginLimiter) Fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	a, ok := l.attempts[ip]
	if !ok || now.Sub(a.last) > l.resetAfter {
		a = &loginAttempt{}
		l.attempts[ip] = a
	}
	a.failures++
	a.last = now
	if a.failures >= l.maxFailures {
		a.blockedUntil = now.Add(l.blockFor)
		a.failures = 0
	}
}

func (l *loginLimiter) Success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func setSessionCookie(w http.ResponseWriter, token string, expires time.Time, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		Expires:  expires,
		MaxAge:   int(ttl.Seconds()),
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})
}

func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" {
		return "/"
	}
	return next
}

func isAPIPath(path string) bool {
	return strings.HasPrefix(path, "/api/")
}

func publicPath(path string) bool {
	switch path {
	case "/login", "/api/v1/login", "/api/v1/session",
		"/setup", "/api/v1/setup", "/favicon.ico":
		return true
	}
	if strings.HasPrefix(path, "/lang/") {
		return true
	}
	return false
}

func unsafeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// sameOrigin bloque les requêtes de formulaire inter-sites quand le navigateur
// fournit Origin. Les scripts sans Origin restent autorisés.
func sameOrigin(r *http.Request) bool {
	site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if site == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	// Fetch sérialise l'origine en "null" pour un POST de formulaire quand la
	// page a une Referrer-Policy no-referrer. Sec-Fetch-Site est interdit
	// d'écriture pour le contenu web : "same-origin" prouve que l'initiateur
	// est bien cette origine. On accepte donc ce seul cas, pas null en général.
	if strings.EqualFold(origin, "null") {
		return site == "same-origin"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// no-referrer faisait sérialiser Origin: null par Safari/Chrome sur les
		// POST de formulaire same-origin. same-origin garde le referrer hors
		// origine et laisse le navigateur envoyer la vraie Origin en local.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func requireAuth(sessions *sessionStore, cfgPath string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if publicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if !configExists(cfgPath) {
			if isAPIPath(r.URL.Path) {
				jsonError(w, i18n.Errorf("configuration initiale requise"), http.StatusServiceUnavailable)
				return
			}
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		if _, ok := sessions.Lookup(sessionToken(r)); !ok {
			if isAPIPath(r.URL.Path) {
				jsonError(w, i18n.Errorf("authentification requise"), http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
			return
		}
		if unsafeMethod(r.Method) && !sameOrigin(r) {
			jsonError(w, i18n.Errorf("origine de la requête refusée"), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loginPageHandler(cfgPath string, sessions *sessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !configExists(cfgPath) {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		if _, ok := sessions.Lookup(sessionToken(r)); ok {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		render(w, r, "login.html", struct {
			Error string
			Next  string
		}{Next: safeNext(r.URL.Query().Get("next"))})
	}
}

func loginSubmitHandler(cfgPath string, sessions *sessionStore, limiter *loginLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		next := safeNext(r.PostForm.Get("next"))
		ip := clientIP(r)
		fail := func(message string, code int) {
			renderStatus(w, r, "login.html", struct {
				Error string
				Next  string
			}{Error: message, Next: next}, code)
		}
		if !limiter.Allow(ip) {
			fail("Trop de tentatives. Réessayez dans quelques instants.", http.StatusTooManyRequests)
			return
		}
		c, err := config.Load(cfgPath)
		if errors.Is(err, os.ErrNotExist) {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		password := r.PostForm.Get("password")
		if c.System.AdminPasswordHash == "" || !auth.Verify(c.System.AdminPasswordHash, password) {
			limiter.Fail(ip)
			fail("Mot de passe incorrect.", http.StatusUnauthorized)
			return
		}
		limiter.Success(ip)
		rehashIfNeeded(cfgPath, c, password)
		sessions.Destroy(sessionToken(r))
		token, expires, err := sessions.Create()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		setSessionCookie(w, token, expires, sessions.ttl)
		http.Redirect(w, r, next, http.StatusSeeOther)
	}
}

func apiLoginHandler(cfgPath string, sessions *sessionStore, limiter *loginLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			jsonError(w, err, http.StatusBadRequest)
			return
		}
		ip := clientIP(r)
		if !limiter.Allow(ip) {
			jsonError(w, i18n.Errorf("trop de tentatives, réessayez plus tard"), http.StatusTooManyRequests)
			return
		}
		c, err := config.Load(cfgPath)
		if errors.Is(err, os.ErrNotExist) {
			jsonError(w, i18n.Errorf("configuration initiale requise"), http.StatusConflict)
			return
		}
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		password := v.Get("password")
		if c.System.AdminPasswordHash == "" || !auth.Verify(c.System.AdminPasswordHash, password) {
			limiter.Fail(ip)
			jsonError(w, i18n.Errorf("identifiants invalides"), http.StatusUnauthorized)
			return
		}
		limiter.Success(ip)
		rehashIfNeeded(cfgPath, c, password)
		sessions.Destroy(sessionToken(r))
		token, expires, err := sessions.Create()
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		setSessionCookie(w, token, expires, sessions.ttl)
		if isJSON {
			writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"expires_at": expires}})
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

func logoutHandler(sessions *sessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessions.Destroy(sessionToken(r))
		clearSessionCookie(w)
		if isAPIPath(r.URL.Path) {
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
}

func sessionHandler(sessions *sessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expires, ok := sessions.Lookup(sessionToken(r))
		resp := map[string]any{"authenticated": ok}
		if ok {
			resp["expires_at"] = expires
		}
		writeJSON(w, resp)
	}
}

func rehashIfNeeded(cfgPath string, c *config.Config, password string) {
	if !auth.NeedsRehash(c.System.AdminPasswordHash) {
		return
	}
	hash, err := auth.Hash(password)
	if err != nil {
		return
	}
	c.System.AdminPasswordHash = hash
	_ = saveConfig(cfgPath, c)
}

func apiPasswordHandler(cfgPath string, sessions *sessionStore, save func(string, *config.Config) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		c, err := config.Load(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		if c.System.AdminPasswordHash == "" || !auth.Verify(c.System.AdminPasswordHash, v.Get("current")) {
			apiFailStatus(w, r, isJSON, "/config", http.StatusForbidden, i18n.Errorf("mot de passe actuel incorrect"))
			return
		}
		next := v.Get("password")
		if next == "" {
			next = v.Get("new_password")
		}
		if len(next) < 8 {
			apiFail(w, r, isJSON, "/config", i18n.Errorf("nouveau mot de passe trop court (8 caractères minimum)"))
			return
		}
		if next != v.Get("confirm") {
			apiFail(w, r, isJSON, "/config", i18n.Errorf("les mots de passe ne correspondent pas"))
			return
		}
		hash, err := auth.Hash(next)
		if err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		c.System.AdminPasswordHash = hash
		if err := save(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		// Un changement de mot de passe invalide toutes les sessions : un jeton
		// volé ne survit pas à la rotation.
		sessions.DestroyAll()
		token, expires, err := sessions.Create()
		if err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		setSessionCookie(w, token, expires, sessions.ttl)
		if isJSON {
			writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"updated": true}})
			return
		}
		http.Redirect(w, r, "/config", http.StatusSeeOther)
	}
}

func renderStatus(w http.ResponseWriter, r *http.Request, name string, data any, code int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	t := templatesByLang[langFromRequest(r)]
	if t == nil {
		t = tpl
	}
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		fmt.Fprintf(os.Stderr, "template %s: %v\n", name, err)
	}
}
