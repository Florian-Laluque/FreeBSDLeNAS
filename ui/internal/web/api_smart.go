package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/nasctl"
)

func registerSmartAPI(mux *http.ServeMux, cfgPath string) {
	mux.HandleFunc("GET /api/v1/smart", func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		st, err := nasctl.ReadSmartState()
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"config": c.System.Smart, "state": st})
	})
	mux.HandleFunc("PUT /api/v1/smart", apiSmartPut(cfgPath))
	mux.HandleFunc("POST /api/v1/smart", func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/system/smart", i18n.Errorf("utiliser _method=PUT"))
			return
		}
		apiSmartPut(cfgPath)(w, r)
	})
	mux.HandleFunc("POST /api/v1/smart/check", func(w http.ResponseWriter, r *http.Request) {
		_, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/system/smart", err)
			return
		}
		st, err := nasctl.SmartRun(cfgPath, true)
		if err != nil {
			apiFail(w, r, isJSON, "/system/smart", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/smart", map[string]any{
			"checked_at": st.CheckedAt, "disks": len(st.Disks), "alerts": len(st.Alerts),
		})
	})
}

func apiSmartPut(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/system/smart", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/system/smart", err)
			return
		}
		atoi := func(key string) int {
			n, _ := strconv.Atoi(strings.TrimSpace(v.Get(key)))
			return n
		}
		c.System.Smart = config.SmartConfig{
			Enabled:      v.Bool("enabled"),
			EveryHours:   atoi("every_hours"),
			WarningTemp:  atoi("warning_temp"),
			CriticalTemp: atoi("critical_temp"),
			Webhook:      strings.TrimSpace(v.Get("webhook")),
			Smartd:       v.Bool("smartd"),
			SelfTest:     strings.TrimSpace(v.Get("self_test")),
		}
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/system/smart", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/system/smart", err)
			return
		}
		if err := reloadSmartd(c); err != nil {
			apiFail(w, r, isJSON, "/system/smart", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/smart", map[string]any{"smart": "updated"})
	}
}

// reloadSmartd applique immédiatement l'activation de smartd.
func reloadSmartd(c *config.Config) error {
	action := "onestop"
	if c.System.Smart.Smartd {
		action = "onerestart"
	}
	out, err := exec.Command("service", "smartd", action).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		// smartd sort en 17 quand aucun disque n'expose SMART (VM, clé USB).
		// Le rc.d masque ce code (exit 1) : on ne fait pas échouer
		// l'enregistrement de la configuration. Sur du matériel réel,
		// smartd démarrera normalement.
		fmt.Fprintf(os.Stderr, "smartd %s: %s\n", action, text)
		return nil
	}
	return nil
}
