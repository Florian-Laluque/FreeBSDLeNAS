package web

import (
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/bastille"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

var jailDatasetRelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*(/[A-Za-z0-9][A-Za-z0-9_.-]*)*$`)

type bastilleStatus struct {
	Installed         bool               `json:"installed"`
	Version           string             `json:"version,omitempty"`
	Configured        bool               `json:"configured"`
	Enable            bool               `json:"enable"`
	Dataset           string             `json:"dataset,omitempty"`
	Prefix            string             `json:"prefix,omitempty"`
	Release           string             `json:"release,omitempty"`
	PkgbaseSet        string             `json:"pkgbase_set,omitempty"`
	BootstrapArchives string             `json:"bootstrap_archives,omitempty"`
	URL               string             `json:"url,omitempty"`
	ConfPath          string             `json:"conf_path,omitempty"`
	Mountpoint        string             `json:"mountpoint,omitempty"`
	Releases          []string           `json:"releases"`
	Templates         []string           `json:"templates"`
	Jails             []bastille.Jail    `json:"jails"`
	Error             string             `json:"error,omitempty"`
	Network           config.JailNetwork `json:"network"`
}

func bastilleManager(c *config.Config) (*bastille.Manager, error) {
	return bastille.New(c)
}

func collectBastilleStatus(c *config.Config) bastilleStatus {
	st := bastilleStatus{
		Enable:            c.Jails.Enable,
		Dataset:           c.Jails.EffectiveDataset(c.Storage),
		Prefix:            c.Jails.EffectivePrefix(),
		Release:           c.Jails.Release,
		PkgbaseSet:        c.Jails.PkgbaseSet,
		BootstrapArchives: c.Jails.BootstrapArchives,
		URL:               c.Jails.URL,
		Network:           c.Jails.Network,
		Releases:          []string{},
		Templates:         []string{},
		Jails:             []bastille.Jail{},
	}
	m, err := bastilleManager(c)
	if err != nil {
		st.Error = err.Error()
		if _, lookErr := exec.LookPath("bastille"); lookErr == nil {
			st.Installed = true
		}
		return st
	}
	st.Installed = m.Installed()
	st.Version = m.Version()
	st.Prefix = m.Prefix
	st.ConfPath = m.ConfPath
	st.Mountpoint = m.Mountpoint
	st.Configured = m.Configured()
	if st.Configured {
		st.Releases = m.ListReleases()
		st.Templates = m.ListTemplates()
		if jails, err := m.ListJails(); err == nil {
			seen := map[string]bool{}
			for _, j := range jails {
				seen[strings.ToLower(j.Name)] = true
			}
			for _, e := range c.Jails.Entries {
				if seen[strings.ToLower(e.Name)] {
					continue
				}
				boot := "off"
				if e.Autostart {
					boot = "on"
				}
				jails = append(jails, bastille.Jail{
					Name: e.Name, State: "non créée", Boot: boot, IP: e.IP,
					Release: e.Release, Template: e.Template, Autostart: e.Autostart,
					Configured: true,
				})
			}
			st.Jails = jails
		} else {
			st.Error = err.Error()
		}
	}
	return st
}

func parseBastilleGlobal(v values, base config.Jails) config.Jails {
	j := base
	j.Enable = v.Bool("enable")
	j.Dataset = strings.TrimSpace(v.Get("dataset"))
	j.Prefix = strings.TrimSpace(v.Get("prefix"))
	j.Release = strings.TrimSpace(v.Get("release"))
	j.PkgbaseSet = strings.TrimSpace(v.Get("pkgbase_set"))
	j.BootstrapArchives = strings.TrimSpace(v.Get("bootstrap_archives"))
	j.URL = strings.TrimSpace(v.Get("url"))
	return j
}

func parseJailNetwork(v values, base config.JailNetwork) config.JailNetwork {
	n := base
	n.Mode = strings.TrimSpace(v.Get("mode"))
	n.Interface = strings.TrimSpace(v.Get("interface"))
	n.Gateway = strings.TrimSpace(v.Get("gateway"))
	n.Gateway6 = strings.TrimSpace(v.Get("gateway6"))
	n.Shared = strings.TrimSpace(v.Get("shared"))
	n.Loopback = strings.TrimSpace(v.Get("loopback"))
	n.VnetType = strings.TrimSpace(v.Get("vnet_type"))
	n.PFExtIf = strings.TrimSpace(v.Get("pf_ext_if"))
	n.PFTable = strings.TrimSpace(v.Get("pf_table"))
	return n
}

func reloadBastille(c *config.Config) error {
	action := "onestop"
	if c.Jails.Enable {
		action = "onerestart"
	}
	cmd := exec.Command("service", "nas_bastille", action)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if !c.Jails.Enable {
			return nil
		}
		return i18n.Errorf("service nas_bastille %s: %s: %w", action, strings.TrimSpace(string(out)), err)
	}
	return nil
}

func commitBastille(cfgPath string, c *config.Config, restart bool) error {
	if err := config.Validate(c); err != nil {
		return err
	}
	if err := saveConfig(cfgPath, c); err != nil {
		return err
	}
	if m, err := bastilleManager(c); err == nil {
		if err := m.Sync(); err != nil {
			return i18n.Errorf("configuration enregistrée, mais sync Bastille échoué: %w", err)
		}
	} else if c.Jails.Enable {
		return err
	}
	if restart {
		if err := reloadBastille(c); err != nil {
			return i18n.Errorf("configuration enregistrée, mais service Bastille non redémarré: %w", err)
		}
	}
	return nil
}

func apiBastilleStatus(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, collectBastilleStatus(c))
	}
}

func apiBastilleConfigGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, c.Jails)
	}
}

func apiBastilleConfigPut(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/bastille", i18n.Errorf("utiliser _method=PUT depuis un formulaire"))
			return
		}
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		c.Jails = parseBastilleGlobal(v, c.Jails)
		if err := commitBastille(cfgPath, c, true); err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		apiWrite(w, r, isJSON, "/bastille", map[string]any{"bastille": "updated"})
	}
}

func apiBastilleNetworkGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, c.Jails.Network)
	}
}

func apiBastilleNetworkPut(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/bastille/network", i18n.Errorf("utiliser _method=PUT depuis un formulaire"))
			return
		}
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/network", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/network", err)
			return
		}
		c.Jails.Network = parseJailNetwork(v, c.Jails.Network)
		if err := commitBastille(cfgPath, c, true); err != nil {
			apiFail(w, r, isJSON, "/bastille/network", err)
			return
		}
		apiWrite(w, r, isJSON, "/bastille/network", map[string]any{"network": "updated"})
	}
}

func apiBastilleInit(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/setup", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/setup", err)
			return
		}
		poolName := strings.TrimSpace(v.Get("pool"))
		rel := strings.TrimSpace(v.Get("dataset"))
		if rel == "" {
			rel = "jails"
		}
		rel = strings.Trim(rel, "/")
		if !jailDatasetRelRE.MatchString(rel) || strings.Contains(rel, "..") {
			apiFail(w, r, isJSON, "/bastille/setup", i18n.Errorf("nom de dataset invalide: %q", rel))
			return
		}
		idx := -1
		for i := range c.Storage.Pools {
			if c.Storage.Pools[i].Name == poolName {
				idx = i
				break
			}
		}
		if idx < 0 {
			apiFail(w, r, isJSON, "/bastille/setup", i18n.Errorf("pool inconnu: %s", poolName))
			return
		}
		dataset := poolName + "/" + rel
		mountpoint := strings.TrimSpace(v.Get("mountpoint"))
		if mountpoint == "" {
			mountpoint = "/mnt/" + dataset
		}
		if !strings.HasPrefix(mountpoint, "/mnt/") || strings.Contains(mountpoint, "..") {
			apiFail(w, r, isJSON, "/bastille/setup", i18n.Errorf("mountpoint invalide: %q", mountpoint))
			return
		}
		exists := false
		for _, d := range c.Storage.Pools[idx].Datasets {
			if d.Name == dataset {
				exists = true
				mountpoint = d.Mountpoint
				break
			}
		}
		if !exists {
			if _, err := exec.Command("zfs", "list", "-H", "-o", "name", dataset).CombinedOutput(); err != nil {
				if out, err := exec.Command("zfs", "create", "-o", "mountpoint="+mountpoint, dataset).CombinedOutput(); err != nil {
					apiFail(w, r, isJSON, "/bastille/setup", i18n.Errorf("zfs create %s: %s: %w", dataset, strings.TrimSpace(string(out)), err))
					return
				}
			}
			c.Storage.Pools[idx].Datasets = append(c.Storage.Pools[idx].Datasets, config.Dataset{Name: dataset, Mountpoint: mountpoint})
		}
		// Le dataset doit être monté avant d'écrire la configuration Bastille.
		if out, err := exec.Command("zfs", "mount", dataset).CombinedOutput(); err != nil &&
			!strings.Contains(string(out), "already mounted") && !strings.Contains(string(out), "filesystem already") {
			apiFail(w, r, isJSON, "/bastille/setup", i18n.Errorf("montage %s: %s: %w", dataset, strings.TrimSpace(string(out)), err))
			return
		}
		c.Storage.JailsDataset = dataset
		c.Jails.Dataset = dataset
		prefix := strings.TrimSpace(v.Get("prefix"))
		if prefix == "" {
			prefix = "bastille"
		}
		c.Jails.Prefix = prefix
		if release := strings.TrimSpace(v.Get("release")); release != "" {
			c.Jails.Release = release
		}
		c.Jails.Enable = true
		if err := commitBastille(cfgPath, c, true); err != nil {
			apiFail(w, r, isJSON, "/bastille/setup", err)
			return
		}
		apiWrite(w, r, isJSON, "/bastille", map[string]any{"dataset": dataset})
	}
}

func apiBastilleBootstrap(cfgPath string, jobs *jobManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		release := strings.TrimSpace(v.Get("release"))
		if release == "" {
			release = c.Jails.Release
		}
		if release == "" {
			apiFail(w, r, isJSON, "/bastille", i18n.Errorf("release requise"))
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		pkgbase := v.Bool("pkgbase")
		id := jobs.Start("bootstrap "+release, func(out io.Writer) error {
			return m.Bootstrap(release, pkgbase, out)
		})
		if id == "" {
			apiFail(w, r, isJSON, "/bastille", i18n.Errorf("impossible de créer le job"))
			return
		}
		if isJSON {
			writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"job": id}})
			return
		}
		http.Redirect(w, r, "/bastille/job/"+id, http.StatusSeeOther)
	}
}

func apiBastilleReleases(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			writeJSON(w, []string{})
			return
		}
		writeJSON(w, m.ListReleases())
	}
}

func apiBastilleReleaseDelete(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		name := r.PathValue("release")
		if name == "" {
			name = strings.TrimSpace(v.Get("release"))
		}
		if name == "" {
			apiFail(w, r, isJSON, "/bastille", i18n.Errorf("release requise"))
			return
		}
		if !v.Bool("confirm") || strings.TrimSpace(v.Get("confirmation")) != name {
			apiFail(w, r, isJSON, "/bastille", i18n.Errorf("confirmation obligatoire: saisissez %s", name))
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille", err)
			return
		}
		if out, err := m.DestroyRelease(name); err != nil {
			apiFail(w, r, isJSON, "/bastille", i18n.Errorf("%s: %w", out, err))
			return
		}
		apiWrite(w, r, isJSON, "/bastille", map[string]any{"deleted": name})
	}
}

func apiBastilleJails(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			writeJSON(w, []bastille.Jail{})
			return
		}
		jails, err := m.ListJails()
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, jails)
	}
}

func parseJailEntry(v values, c *config.Config) (config.JailEntry, error) {
	e := config.JailEntry{
		Name:      strings.TrimSpace(v.Get("name")),
		Release:   strings.TrimSpace(v.Get("release")),
		IP:        strings.TrimSpace(v.Get("ip")),
		Interface: strings.TrimSpace(v.Get("interface")),
		VNET:      v.Bool("vnet"),
		Template:  strings.TrimSpace(v.Get("template")),
		Autostart: v.Bool("autostart"),
		Priority:  0,
		Type:      strings.TrimSpace(v.Get("type")),
	}
	n, err := parseOptionalInt(v, "priority")
	if err != nil {
		return e, err
	}
	e.Priority = n
	for _, tag := range splitSMBList(v.Get("tags")) {
		e.Tags = append(e.Tags, tag)
	}
	mounts, err := v.Mounts("mounts")
	if err != nil {
		return e, err
	}
	e.Mounts = mounts
	if e.Release == "" {
		e.Release = c.Jails.Release
	}
	return e, nil
}

func apiBastilleJailCreate(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		entry, err := parseJailEntry(v, c)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		if entry.Name == "" || entry.Release == "" {
			apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("nom et release requis"))
			return
		}
		for _, existing := range c.Jails.Entries {
			if strings.EqualFold(existing.Name, entry.Name) {
				apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("jail déjà déclarée: %s", entry.Name))
				return
			}
		}
		tmp := *c
		tmp.Jails.Entries = append(append([]config.JailEntry{}, c.Jails.Entries...), entry)
		if err := config.Validate(&tmp); err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		if err := m.CreateJail(entry); err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		c.Jails.Entries = append(c.Jails.Entries, entry)
		if err := commitBastille(cfgPath, c, false); err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("jail créée mais configuration non enregistrée: %w", err))
			return
		}
		if entry.Template != "" {
			if out, err := m.ApplyTemplate(entry.Name, entry.Template); err != nil {
				apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("jail créée mais template échoué: %s: %w", out, err))
				return
			}
		}
		if v.Bool("start") {
			if err := m.AddAlias(entry); err != nil {
				apiFail(w, r, isJSON, "/bastille/jails", err)
				return
			}
			// Avec des montages, redémarrer pour que le fstab soit appliqué
			// (bastille create démarre la jail avant l'écriture du fstab).
			var out string
			var err error
			if len(entry.Mounts) > 0 {
				out, err = m.Restart(entry.Name)
			} else {
				out, err = m.Start(entry.Name)
			}
			if err != nil {
				apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("jail créée mais démarrage échoué: %s: %w", out, err))
				return
			}
		} else {
			// `bastille create` démarre la jail par défaut.
			_, _ = m.Stop(entry.Name)
		}
		apiWrite(w, r, isJSON, "/bastille/jails", map[string]any{"created": entry.Name})
	}
}

func apiBastilleJailAction(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		name := r.PathValue("name")
		action := strings.ToLower(r.PathValue("action"))
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		entry, _ := findJailEntry(c, name)
		var out string
		switch action {
		case "start":
			if err := m.AddAlias(entry); err != nil {
				apiFail(w, r, isJSON, "/bastille/jails", err)
				return
			}
			out, err = m.Start(name)
		case "stop":
			out, err = m.Stop(name)
		case "restart":
			out, err = m.Restart(name)
		case "destroy":
			if !v.Bool("confirm") || strings.TrimSpace(v.Get("confirmation")) != name {
				apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("confirmation obligatoire: saisissez %s", name))
				return
			}
			out, err = m.Destroy(name)
			if err == nil {
				m.RemoveAlias(entry)
				c.Jails.Entries = removeJailEntry(c.Jails.Entries, name)
				if err := commitBastille(cfgPath, c, false); err != nil {
					apiFail(w, r, isJSON, "/bastille/jails", err)
					return
				}
			}
		default:
			apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("action inconnue: %q", action))
			return
		}
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("%s: %w", out, err))
			return
		}
		apiWrite(w, r, isJSON, "/bastille/jails", map[string]any{"output": out, "action": action})
	}
}

func findJailEntry(c *config.Config, name string) (config.JailEntry, bool) {
	for _, e := range c.Jails.Entries {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return config.JailEntry{}, false
}

func removeJailEntry(entries []config.JailEntry, name string) []config.JailEntry {
	out := make([]config.JailEntry, 0, len(entries))
	for _, e := range entries {
		if !strings.EqualFold(e.Name, name) {
			out = append(out, e)
		}
	}
	return out
}

func apiBastilleJobGet(jobs *jobManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		j, ok := jobs.Get(r.PathValue("id"))
		if !ok {
			jsonError(w, i18n.Errorf("job inconnu"), http.StatusNotFound)
			return
		}
		writeJSON(w, j)
	}
}

func registerBastilleAPI(mux *http.ServeMux, cfgPath string, jobs *jobManager) {
	mux.HandleFunc("GET /api/v1/bastille/status", apiBastilleStatus(cfgPath))
	mux.HandleFunc("GET /api/v1/bastille/config", apiBastilleConfigGet(cfgPath))
	for _, method := range []string{"PUT", "POST"} {
		mux.HandleFunc(method+" /api/v1/bastille/config", apiBastilleConfigPut(cfgPath))
	}
	mux.HandleFunc("GET /api/v1/bastille/network", apiBastilleNetworkGet(cfgPath))
	for _, method := range []string{"PUT", "POST"} {
		mux.HandleFunc(method+" /api/v1/bastille/network", apiBastilleNetworkPut(cfgPath))
	}
	mux.HandleFunc("POST /api/v1/bastille/init", apiBastilleInit(cfgPath))
	mux.HandleFunc("POST /api/v1/bastille/bootstrap", apiBastilleBootstrap(cfgPath, jobs))
	mux.HandleFunc("GET /api/v1/bastille/releases", apiBastilleReleases(cfgPath))
	mux.HandleFunc("DELETE /api/v1/bastille/releases/{release}", apiBastilleReleaseDelete(cfgPath))
	mux.HandleFunc("POST /api/v1/bastille/releases/delete", apiBastilleReleaseDelete(cfgPath))
	mux.HandleFunc("GET /api/v1/bastille/jails", apiBastilleJails(cfgPath))
	mux.HandleFunc("POST /api/v1/bastille/jails", apiBastilleJailCreate(cfgPath))
	mux.HandleFunc("POST /api/v1/bastille/jails/{name}/console/ticket", apiConsoleTicket(cfgPath))
	mux.HandleFunc("GET /api/v1/bastille/jails/{name}/console", consoleWSHandler(cfgPath))
	mux.HandleFunc("PUT /api/v1/bastille/jails/{name}/mounts", apiBastilleJailMounts(cfgPath))
	mux.HandleFunc("POST /api/v1/bastille/jails/{name}/mounts", apiBastilleJailMounts(cfgPath))
	mux.HandleFunc("POST /api/v1/bastille/jails/{name}/{action}", apiBastilleJailAction(cfgPath))
	mux.HandleFunc("GET /api/v1/bastille/jobs/{id}", apiBastilleJobGet(jobs))
	registerBastilleTemplatesAPI(mux, cfgPath, jobs)
}

// apiBastilleJailMounts remplace les montages déclarés d'une jail existante.
// La configuration est enregistrée puis synchronisée via Bastille (fstab) ;
// la jail est redémarrée si elle tourne pour appliquer les montages.
func apiBastilleJailMounts(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		if r.Method == http.MethodPost && r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/bastille/jails", i18n.Errorf("utiliser _method=PUT"))
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		idx := -1
		for i := range c.Jails.Entries {
			if strings.EqualFold(c.Jails.Entries[i].Name, name) {
				idx = i
				break
			}
		}
		if idx < 0 {
			apiFail(w, r, isJSON, "/bastille/jails", i18n.Errorf("jail inconnue: %s", name))
			return
		}
		mounts, err := v.Mounts("mounts")
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		c.Jails.Entries[idx].Mounts = mounts
		if err := commitBastille(cfgPath, c, false); err != nil {
			apiFail(w, r, isJSON, "/bastille/jails", err)
			return
		}
		if m, err := bastilleManager(c); err == nil {
			// Redémarrage best-effort : une jail arrêtée n'a rien à appliquer.
			if _, err := m.Restart(name); err != nil {
				apiWrite(w, r, isJSON, "/bastille/jails", map[string]any{
					"mounts": mounts, "warning": "montages enregistrés ; redémarrez la jail pour les appliquer",
				})
				return
			}
		}
		apiWrite(w, r, isJSON, "/bastille/jails", map[string]any{"mounts": len(mounts)})
	}
}
