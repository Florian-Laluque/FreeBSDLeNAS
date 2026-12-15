// Package web — serveur HTTPS + HTMX de l'interface d'administration.
package web

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/tlsutil"
)

// Serve démarre l'UI. Les certificats sont requis : pas de HTTP en clair.
func Serve(args []string, cfgPath string) error {
	listen := "0.0.0.0:8181"
	cert, key := "", ""
	var err error

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--listen":
			if i+1 < len(args) {
				listen = args[i+1]
				i++
			}
		case "--cert":
			if i+1 < len(args) {
				cert = args[i+1]
				i++
			}
		case "--key":
			if i+1 < len(args) {
				key = args[i+1]
				i++
			}
		default:
			return i18n.Errorf("option inconnue: %s", args[i])
		}
	}
	if cert == "" || key == "" {
		dir := os.Getenv("NAS_TLS_DIR")
		if dir == "" {
			dir = "/conf/ui"
		}
		cert, key, err = tlsutil.Ensure(dir)
		if err != nil {
			return err
		}
	}

	mux := http.NewServeMux()
	sessions := newSessionStore(sessionTTL)
	limiter := newLoginLimiter()
	jobs := newJobManager()
	register(mux, cfgPath, sessions, limiter, jobs)

	srv := &http.Server{
		Addr:              listen,
		Handler:           requireAuth(sessions, cfgPath, securityHeaders(mux)),
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	err = srv.ListenAndServeTLS(cert, key)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
