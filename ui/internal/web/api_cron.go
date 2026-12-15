package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

// registerCronAPI expose les tâches planifiées déclarées dans config.json.
// apply-config les écrit dans /etc/cron.d/nas ; aucune écriture directe.
func registerCronAPI(mux *http.ServeMux, cfgPath string) {
	mux.HandleFunc("GET /api/v1/system/cron", func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(c.System.Cron)
	})
	mux.HandleFunc("PUT /api/v1/system/cron", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		raw, ok := v.m["jobs"]
		if !ok {
			apiFail(w, r, isJSON, "/system/cron", i18n.Errorf("champ jobs requis"))
			return
		}
		b, _ := json.Marshal(raw)
		var jobs []config.CronJob
		if err := json.Unmarshal(b, &jobs); err != nil {
			apiFail(w, r, isJSON, "/system/cron", i18n.Errorf("jobs: %w", err))
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		c.System.Cron = jobs
		if err := saveValidated(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/cron", map[string]any{"jobs": len(jobs)})
	})
	mux.HandleFunc("POST /api/v1/system/cron", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		job := config.CronJob{
			Name:     strings.TrimSpace(v.Get("name")),
			Schedule: strings.TrimSpace(v.Get("schedule")),
			Command:  strings.TrimSpace(v.Get("command")),
			User:     strings.TrimSpace(v.Get("user")),
			Enabled:  !v.Has("enabled") || v.Bool("enabled"),
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		for _, existing := range c.System.Cron {
			if strings.EqualFold(existing.Name, job.Name) {
				apiFail(w, r, isJSON, "/system/cron", i18n.Errorf("tâche déjà déclarée: %s", job.Name))
				return
			}
		}
		c.System.Cron = append(c.System.Cron, job)
		if err := saveValidated(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/cron", map[string]any{"created": job.Name})
	})
	deleteJob := func(w http.ResponseWriter, r *http.Request, name string, isJSON bool) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		var kept []config.CronJob
		found := false
		for _, j := range c.System.Cron {
			if strings.EqualFold(j.Name, name) {
				found = true
				continue
			}
			kept = append(kept, j)
		}
		if !found {
			apiFail(w, r, isJSON, "/system/cron", i18n.Errorf("tâche inconnue: %s", name))
			return
		}
		c.System.Cron = kept
		if err := saveValidated(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/system/cron", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/cron", map[string]any{"deleted": name})
	}
	mux.HandleFunc("DELETE /api/v1/system/cron/{name}", func(w http.ResponseWriter, r *http.Request) {
		deleteJob(w, r, r.PathValue("name"), true)
	})
	mux.HandleFunc("POST /api/v1/system/cron/{name}", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.PostFormValue("_method") != "DELETE" {
			apiFail(w, r, false, "/system/cron", i18n.Errorf("utiliser _method=DELETE"))
			return
		}
		deleteJob(w, r, r.PathValue("name"), false)
	})
}

// saveValidated valide puis enregistre la configuration (donc régénère
// /etc/cron.d/nas via apply-config).
func saveValidated(cfgPath string, c *config.Config) error {
	if err := config.Validate(c); err != nil {
		return err
	}
	return saveConfig(cfgPath, c)
}
