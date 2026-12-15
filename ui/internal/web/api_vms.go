package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/vmbhyve"
)

func registerVMsAPI(mux *http.ServeMux, cfgPath string) {
	mux.HandleFunc("GET /api/v1/vms", func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		resp := map[string]any{
			"enable":    c.VMs.Enable,
			"dataset":   c.VMs.Dataset,
			"switch":    c.VMs.EffectiveSwitch(),
			"interface": c.VMs.Interface,
			"entries":   c.VMs.Entries,
		}
		if m, err := vmbhyve.New(c); err == nil {
			ok, reason := m.Available()
			resp["available"] = ok
			resp["reason"] = reason
			if ok {
				if list, err := m.List(); err == nil {
					resp["list"] = list
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	putConfig := func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		c.VMs.Enable = v.Bool("enable")
		c.VMs.Dataset = strings.TrimSpace(v.Get("dataset"))
		c.VMs.Switch = strings.TrimSpace(v.Get("switch"))
		c.VMs.Interface = strings.TrimSpace(v.Get("interface"))
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		if m, err := vmbhyve.New(c); err == nil {
			_ = m.Sync()
		}
		apiWrite(w, r, isJSON, "/vms", map[string]any{"config": "updated"})
	}
	mux.HandleFunc("PUT /api/v1/vms/config", putConfig)
	mux.HandleFunc("POST /api/v1/vms/config", func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/vms", i18n.Errorf("utiliser _method=PUT"))
			return
		}
		putConfig(w, r)
	})
	mux.HandleFunc("POST /api/v1/vms", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		e := config.VMEntry{
			Name:      strings.TrimSpace(v.Get("name")),
			CPUs:      atoiDefault(v.Get("cpus"), 2),
			Memory:    strings.TrimSpace(v.Get("memory")),
			Disk:      strings.TrimSpace(v.Get("disk")),
			Loader:    strings.TrimSpace(v.Get("loader")),
			Template:  strings.TrimSpace(v.Get("template")),
			Autostart: v.Bool("autostart"),
		}
		if e.Memory == "" {
			e.Memory = "2G"
		}
		if e.Disk == "" {
			e.Disk = "20G"
		}
		for _, existing := range c.VMs.Entries {
			if strings.EqualFold(existing.Name, e.Name) {
				apiFail(w, r, isJSON, "/vms", i18n.Errorf("VM déjà déclarée: %s", e.Name))
				return
			}
		}
		c.VMs.Entries = append(c.VMs.Entries, e)
		c.VMs.Enable = true
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		if m, err := vmbhyve.New(c); err == nil {
			if err := m.Sync(); err != nil {
				apiFail(w, r, isJSON, "/vms", err)
				return
			}
		}
		apiWrite(w, r, isJSON, "/vms", map[string]any{"created": e.Name})
	})
	mux.HandleFunc("POST /api/v1/vms/{name}/{action}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		action := r.PathValue("action")
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		found := false
		for _, e := range c.VMs.Entries {
			if strings.EqualFold(e.Name, name) {
				found = true
				break
			}
		}
		if !found {
			apiFail(w, r, isJSON, "/vms", i18n.Errorf("VM inconnue: %s", name))
			return
		}
		m, err := vmbhyve.New(c)
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		var out string
		switch action {
		case "start":
			out, err = m.Start(name)
		case "stop":
			out, err = m.Stop(name)
		case "restart":
			out, err = m.Restart(name)
		case "destroy":
			if !v.Bool("confirm") || strings.TrimSpace(v.Get("confirmation")) != name {
				apiFail(w, r, isJSON, "/vms", i18n.Errorf("destruction refusée : confirm=true et confirmation=%q requis", name))
				return
			}
			out, err = m.Destroy(name)
			if err == nil {
				var kept []config.VMEntry
				for _, e := range c.VMs.Entries {
					if !strings.EqualFold(e.Name, name) {
						kept = append(kept, e)
					}
				}
				c.VMs.Entries = kept
				c.VMs.Enable = len(kept) > 0
				err = saveConfig(cfgPath, c)
			}
		default:
			apiFail(w, r, isJSON, "/vms", i18n.Errorf("action inconnue: %s", action))
			return
		}
		if err != nil {
			apiFail(w, r, isJSON, "/vms", err)
			return
		}
		apiWrite(w, r, isJSON, "/vms", map[string]any{"action": action, "name": name, "output": out})
	})
}

func atoiDefault(s string, def int) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return def
		}
		n = n*10 + int(r-'0')
	}
	return n
}
