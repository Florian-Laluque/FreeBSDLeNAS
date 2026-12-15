package web

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/zfs"
)

// registerISCSIAPI expose les cibles iSCSI. Le fichier /etc/ctl.conf est
// toujours régénéré par apply-config ; l'API redémarre ctld dans la foulée.
func registerISCSIAPI(mux *http.ServeMux, cfgPath string) {
	mux.HandleFunc("GET /api/v1/services/iscsi", func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(c.Services.ISCSI)
	})
	mux.HandleFunc("POST /api/v1/services/iscsi/targets", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		t := config.ISCSITarget{
			Name: strings.TrimSpace(v.Get("name")),
			Zvol: strings.TrimSpace(v.Get("zvol")),
		}
		for _, existing := range c.Services.ISCSI.Targets {
			if strings.EqualFold(existing.Name, t.Name) {
				apiFail(w, r, isJSON, "/shares/iscsi", i18n.Errorf("cible déjà déclarée: %s", t.Name))
				return
			}
			if existing.Zvol == t.Zvol {
				apiFail(w, r, isJSON, "/shares/iscsi", i18n.Errorf("zvol déjà utilisé par %s", existing.Name))
				return
			}
		}
		if !zfs.VolumeExists(t.Zvol) {
			apiFail(w, r, isJSON, "/shares/iscsi", i18n.Errorf("zvol inexistant: %s", t.Zvol))
			return
		}
		c.Services.ISCSI.Targets = append(c.Services.ISCSI.Targets, t)
		c.Services.ISCSI.Enable = true
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		if err := reloadCTLD(c); err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		apiWrite(w, r, isJSON, "/shares/iscsi", map[string]any{"created": t.Name})
	})
	deleteTarget := func(w http.ResponseWriter, r *http.Request, name string, isJSON bool) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		var kept []config.ISCSITarget
		found := false
		for _, t := range c.Services.ISCSI.Targets {
			if strings.EqualFold(t.Name, name) {
				found = true
				continue
			}
			kept = append(kept, t)
		}
		if !found {
			apiFail(w, r, isJSON, "/shares/iscsi", i18n.Errorf("cible inconnue: %s", name))
			return
		}
		c.Services.ISCSI.Targets = kept
		c.Services.ISCSI.Enable = len(kept) > 0
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		if err := reloadCTLD(c); err != nil {
			apiFail(w, r, isJSON, "/shares/iscsi", err)
			return
		}
		apiWrite(w, r, isJSON, "/shares/iscsi", map[string]any{"deleted": name})
	}
	mux.HandleFunc("DELETE /api/v1/services/iscsi/targets/{name}", func(w http.ResponseWriter, r *http.Request) {
		deleteTarget(w, r, r.PathValue("name"), true)
	})
	mux.HandleFunc("POST /api/v1/services/iscsi/targets/{name}", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.PostFormValue("_method") != "DELETE" {
			apiFail(w, r, false, "/shares/iscsi", i18n.Errorf("utiliser _method=DELETE"))
			return
		}
		deleteTarget(w, r, r.PathValue("name"), false)
	})
}

// reloadCTLD applique immédiatement les cibles : un portail iSCSI qui attend
// un reboot n'est pas acceptable depuis l'UI.
func reloadCTLD(c *config.Config) error {
	action := "onestop"
	if c.Services.ISCSI.Enable {
		action = "onerestart"
	}
	out, err := exec.Command("service", "ctld", action).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		lower := strings.ToLower(text)
		// Arrêt d'un service déjà arrêté : pas une erreur.
		if action == "onestop" && (lower == "" || strings.Contains(lower, "not running")) {
			return nil
		}
		return i18n.Errorf("service ctld %s: %s: %w", action, text, err)
	}
	return nil
}
