package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/auth"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/nasctl"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/system"
)

// values abstrait les paramètres JSON et les formulaires HTML : un seul
// endpoint sert les scripts (JSON) et l'UI (form-urlencoded).
type values struct{ m map[string]any }

func (v values) Get(k string) string {
	x, ok := v.m[k]
	if !ok {
		return ""
	}
	if s, ok := x.(string); ok {
		return s
	}
	return fmt.Sprint(x)
}

func (v values) Has(k string) bool {
	_, ok := v.m[k]
	return ok
}

// Strings accepte un tableau JSON ([]any) ou une chaîne séparée par des
// virgules/espaces (formulaire HTML). Utilisé notamment pour network.dns.
func (v values) Strings(k string) []string {
	x, ok := v.m[k]
	if !ok {
		return nil
	}
	switch t := x.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s := strings.TrimSpace(fmt.Sprint(e)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	case string:
		return splitSMBList(t)
	default:
		return splitSMBList(fmt.Sprint(t))
	}
}

// Vdevs accepte un tableau JSON ou, depuis un formulaire, les champs
// vdev_type et disks (séparés par des virgules).
func (v values) Vdevs() ([]config.Vdev, error) {
	if raw, ok := v.m["vdevs"]; ok {
		b, _ := json.Marshal(raw)
		var out []config.Vdev
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	kind := v.Get("vdev_type")
	if kind == "" {
		kind = "stripe"
	}
	raw := strings.Split(v.Get("disks"), ",")
	disks := make([]string, 0, len(raw))
	for _, d := range raw {
		if d = strings.TrimSpace(d); d != "" {
			disks = append(disks, d)
		}
	}
	return []config.Vdev{{Type: kind, Disks: disks}}, nil
}

// Mounts accepte un tableau JSON de JailMount ou, depuis un formulaire, une
// ligne par montage au format source:target[:ro|rw] (ro par défaut).
func (v values) Mounts(k string) ([]config.JailMount, error) {
	raw, ok := v.m[k]
	if !ok {
		return nil, nil
	}
	if _, isArr := raw.([]any); isArr {
		b, _ := json.Marshal(raw)
		var out []config.JailMount
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, i18n.Errorf("mounts: %w", err)
		}
		return out, nil
	}
	var out []config.JailMount
	for i, line := range strings.Split(fmt.Sprint(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 2 {
			return nil, i18n.Errorf("mount ligne %d invalide: %q (source:target[:ro|rw])", i+1, line)
		}
		mnt := config.JailMount{
			Source:   strings.TrimSpace(parts[0]),
			Target:   strings.TrimSpace(parts[1]),
			ReadOnly: true,
		}
		if len(parts) >= 3 && strings.TrimSpace(parts[2]) == "rw" {
			mnt.ReadOnly = false
		}
		out = append(out, mnt)
	}
	return out, nil
}

func (v values) Bool(k string) bool {
	s := strings.ToLower(v.Get(k))
	return s == "on" || s == "true" || s == "1" || s == "yes"
}

func apiValues(r *http.Request) (values, bool, error) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var m map[string]any
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&m); err != nil {
			if err == io.EOF {
				// POST sans corps (start/stop/restart) : paramètres vides.
				return values{map[string]any{}}, true, nil
			}
			return values{}, true, err
		}
		return values{m}, true, nil
	}
	if err := r.ParseForm(); err != nil {
		return values{}, false, err
	}
	m := make(map[string]any, len(r.PostForm))
	for k, vv := range r.PostForm {
		// Dernière valeur : les cases à cocher « défaut oui » utilisent un
		// champ caché 0 suivi de la case 1 ; sans case, la valeur 0 reste.
		if len(vv) > 0 {
			m[k] = vv[len(vv)-1]
		}
	}
	return values{m}, false, nil
}

func apiWrite(w http.ResponseWriter, r *http.Request, isJSON bool, redirect string, data any) {
	if isJSON {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
		return
	}
	sep := "?"
	if strings.Contains(redirect, "?") {
		sep = "&"
	}
	http.Redirect(w, r, redirect+sep+"ok=1", http.StatusSeeOther)
}

func apiMutate(cfgPath, redirect string, fn func(values, *config.Config, *http.Request) error) http.HandlerFunc {
	return apiMutateAfter(cfgPath, redirect, fn, nil)
}

// apiMutateAfter ajoute un crochet après l'écriture de la configuration, pour
// recharger un service (NFS) une fois les fichiers générés à jour.
func apiMutateAfter(cfgPath, redirect string, fn func(values, *config.Config, *http.Request) error, after func(*config.Config) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, redirect, err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, redirect, err)
			return
		}
		if err := fn(v, c, r); err != nil {
			apiFail(w, r, isJSON, redirect, err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, redirect, err)
			return
		}
		if after != nil {
			if err := after(c); err != nil {
				apiFail(w, r, isJSON, redirect, err)
				return
			}
		}
		apiWrite(w, r, isJSON, redirect, map[string]any{"pools": len(c.Storage.Pools)})
	}
}

func apiList(cfgPath string, select_ func(*config.Config) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(select_(c))
	}
}

func apiConfigGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Config-Present", fmt.Sprint(configExists(cfgPath)))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"config_present": configExists(cfgPath),
			"config":         c,
		})
	}
}

func apiConfigPut(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/config", i18n.Errorf("utiliser _method=PUT depuis un formulaire"))
			return
		}
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		var data []byte
		if raw, ok := v.m["config"]; ok {
			// Accepte {"config":"<json>"} (formulaire) et {"config":{...}}
			// (rejeu direct de GET /api/v1/config).
			if text, isString := raw.(string); isString {
				data = []byte(text)
			} else {
				data, err = json.Marshal(raw)
			}
		} else if isJSON {
			data, err = json.Marshal(v.m)
		} else {
			err = i18n.Errorf("champ config vide")
		}
		if err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		if !json.Valid(data) {
			apiFail(w, r, isJSON, "/config", i18n.Errorf("JSON invalide"))
			return
		}
		if err := nasctl.Write(cfgPath, data); err != nil {
			apiFail(w, r, isJSON, "/config", err)
			return
		}
		apiWrite(w, r, isJSON, "/config", map[string]any{"written": len(data)})
	}
}

func apiSetup(cfgPath string, sessions *sessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if configExists(cfgPath) {
			apiFailStatus(w, r, isJSONRequest(r), "/setup", http.StatusConflict, i18n.Errorf("configuration déjà initialisée"))
			return
		}
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/setup", err)
			return
		}
		password := v.Get("password")
		if len(password) < 8 {
			apiFail(w, r, isJSON, "/setup", i18n.Errorf("mot de passe trop court (8 caractères minimum)"))
			return
		}
		if password != v.Get("confirm") {
			apiFail(w, r, isJSON, "/setup", i18n.Errorf("les mots de passe ne correspondent pas"))
			return
		}
		hash, err := auth.Hash(password)
		if err != nil {
			apiFail(w, r, isJSON, "/setup", err)
			return
		}
		c := config.Default()
		c.System.AdminPasswordHash = hash
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/setup", err)
			return
		}
		token, expires, err := sessions.Create()
		if err != nil {
			apiFail(w, r, isJSON, "/setup", err)
			return
		}
		setSessionCookie(w, token, expires, sessions.ttl)
		apiWrite(w, r, isJSON, "/", map[string]any{"setup": "ok"})
	}
}

func registerAPI(mux *http.ServeMux, cfgPath string, sessions *sessionStore, limiter *loginLimiter, jobs *jobManager) {
	mux.HandleFunc("POST /api/v1/login", apiLoginHandler(cfgPath, sessions, limiter))
	mux.HandleFunc("POST /api/v1/logout", logoutHandler(sessions))
	mux.HandleFunc("GET /api/v1/session", sessionHandler(sessions))
	mux.HandleFunc("POST /api/v1/password", apiPasswordHandler(cfgPath, sessions, saveConfig))
	mux.HandleFunc("POST /api/v1/setup", apiSetup(cfgPath, sessions))
	registerNetworkAPI(mux, cfgPath)
	registerCronAPI(mux, cfgPath)
	registerSmartAPI(mux, cfgPath)
	registerISCSIAPI(mux, cfgPath)
	registerVMsAPI(mux, cfgPath)
	registerSlotsAPI(mux, cfgPath)
	registerAccountsAPI(mux, cfgPath)
	mux.HandleFunc("GET /api/v1/files/browse", apiFilesBrowse(cfgPath))
	registerZFSAPI(mux, cfgPath)
	registerBastilleAPI(mux, cfgPath, jobs)
	mux.HandleFunc("GET /api/v1/status", apiStatusHandler(cfgPath))
	mux.HandleFunc("GET /api/v1/dashboard", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(system.Collect(cfgPath))
	})

	mux.HandleFunc("GET /api/v1/config", apiConfigGet(cfgPath))
	for _, method := range []string{"PUT", "POST"} {
		mux.HandleFunc(method+" /api/v1/config", apiConfigPut(cfgPath))
	}
	mux.HandleFunc("GET /api/v1/pools", apiList(cfgPath, func(c *config.Config) any { return c.Storage.Pools }))
	mux.HandleFunc("POST /api/v1/pools", apiMutate(cfgPath, "/storage", func(v values, c *config.Config, r *http.Request) error {
		return addPool(c, v.Get("name"))
	}))
	for _, method := range []string{"DELETE", "POST"} {
		mux.HandleFunc(method+" /api/v1/pools/{name}", func(w http.ResponseWriter, r *http.Request) {
			isDel := r.Method == http.MethodDelete
			v, isJSON, err := apiValues(r)
			if err != nil && !isDel {
				jsonError(w, err, http.StatusBadRequest)
				return
			}
			if !isDel && v.Get("_method") != "DELETE" {
				jsonError(w, i18n.Errorf("utiliser _method=DELETE depuis un formulaire"), http.StatusBadRequest)
				return
			}
			name := r.PathValue("name")
			c, err := loadConfig(cfgPath)
			if err != nil {
				jsonError(w, err, http.StatusInternalServerError)
				return
			}
			removePool(c, name)
			if err := saveConfig(cfgPath, c); err != nil {
				jsonError(w, err, http.StatusBadRequest)
				return
			}
			apiWrite(w, r, isJSON, "/storage", map[string]any{"deleted": name})
		})
	}

	// SMB : réglages globaux, puis partages.
	mux.HandleFunc("GET /api/v1/services/smb", apiSMBGlobalGet(cfgPath))
	for _, method := range []string{"PUT", "POST"} {
		mux.HandleFunc(method+" /api/v1/services/smb", apiSMBGlobalPut(cfgPath))
	}
	mux.HandleFunc("POST /api/v1/services/smb/reload", apiSMBReload(cfgPath))

	mux.HandleFunc("GET /api/v1/shares/smb", apiList(cfgPath, func(c *config.Config) any { return c.Services.SMB.Shares }))
	mux.HandleFunc("POST /api/v1/shares/smb", apiSMBShareCreate(cfgPath))
	mux.HandleFunc("GET /api/v1/shares/smb/{name}", apiSMBShareGet(cfgPath))
	mux.HandleFunc("PUT /api/v1/shares/smb/{name}", apiSMBShareUpdate(cfgPath))
	mux.HandleFunc("DELETE /api/v1/shares/smb/{name}", apiSMBShareDelete(cfgPath))
	mux.HandleFunc("POST /api/v1/shares/smb/{name}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PostFormValue("_method") {
		case "PUT":
			apiSMBShareUpdate(cfgPath)(w, r)
		case "DELETE":
			apiSMBShareDelete(cfgPath)(w, r)
		default:
			apiFail(w, r, false, "/shares/smb/shares", i18n.Errorf("utiliser _method=PUT ou _method=DELETE"))
		}
	})

	mux.HandleFunc("GET /api/v1/shares/nfs", apiList(cfgPath, func(c *config.Config) any { return c.Services.NFS.Exports }))
	mux.HandleFunc("POST /api/v1/shares/nfs", apiMutateAfter(cfgPath, "/shares/nfs", func(v values, c *config.Config, r *http.Request) error {
		return addNFSExport(c, v.Get("path"), v.Get("clients"), v.Get("options"))
	}, reloadNFS))
	mux.HandleFunc("DELETE /api/v1/shares/nfs/{path...}", func(w http.ResponseWriter, r *http.Request) {
		isJSON := r.Method == http.MethodDelete
		name := r.PathValue("path")
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/nfs", err)
			return
		}
		removeNFSExport(c, name)
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/nfs", err)
			return
		}
		if err := reloadNFS(c); err != nil {
			apiFail(w, r, isJSON, "/shares/nfs", err)
			return
		}
		apiWrite(w, r, isJSON, "/shares/nfs", map[string]any{"deleted": name})
	})
	mux.HandleFunc("POST /api/v1/shares/nfs/{path...}", func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("_method") != "DELETE" {
			apiFail(w, r, false, "/shares/nfs", i18n.Errorf("utiliser _method=DELETE depuis un formulaire"))
			return
		}
		isJSON := isJSONRequest(r)
		name := r.PathValue("path")
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/nfs", err)
			return
		}
		removeNFSExport(c, name)
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/nfs", err)
			return
		}
		if err := reloadNFS(c); err != nil {
			apiFail(w, r, isJSON, "/shares/nfs", err)
			return
		}
		apiWrite(w, r, isJSON, "/shares/nfs", map[string]any{"deleted": name})
	})
}
