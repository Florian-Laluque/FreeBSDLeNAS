package web

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/bastille"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

type templateCatalogCache struct {
	mu      sync.Mutex
	items   []bastille.TemplateInfo
	fetched time.Time
	source  string
}

var templateCache templateCatalogCache

func currentTemplateCatalog() ([]bastille.TemplateInfo, string) {
	templateCache.mu.Lock()
	defer templateCache.mu.Unlock()
	if len(templateCache.items) > 0 && time.Since(templateCache.fetched) < time.Hour {
		return append([]bastille.TemplateInfo(nil), templateCache.items...), templateCache.source
	}
	return append([]bastille.TemplateInfo(nil), bastille.DefaultCatalog...), "static"
}

func fetchRemoteCatalog() ([]bastille.TemplateInfo, error) {
	client := &http.Client{Timeout: 12 * time.Second}
	req, err := http.NewRequest(http.MethodGet,
		"https://api.github.com/repos/BastilleBSD/templates/git/trees/main?recursive=1", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "FreeBSDLeNAS")
	resp, err := client.Do(req)
	if err != nil {
		return nil, i18n.Errorf("GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, i18n.Errorf("GitHub: HTTP %d", resp.StatusCode)
	}
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&tree); err != nil {
		return nil, i18n.Errorf("GitHub JSON: %w", err)
	}
	seen := map[string]bool{}
	var items []bastille.TemplateInfo
	for _, e := range tree.Tree {
		if !strings.HasSuffix(e.Path, "/Bastillefile") {
			continue
		}
		name := strings.TrimSuffix(e.Path, "/Bastillefile")
		if !templateNameRE.MatchString(name) || seen[name] {
			continue
		}
		seen[name] = true
		items = append(items, bastille.TemplateInfo{Name: name, Description: bastille.DescribeTemplate(name)})
	}
	// Les templates embarqués restent visibles même après un rafraîchissement
	// GitHub, et ne dépendent pas de leur présence dans BastilleBSD/templates.
	for _, t := range bastille.BuiltinCatalog() {
		if !seen[t.Name] {
			seen[t.Name] = true
			items = append(items, t)
		}
	}
	if len(items) == 0 {
		return nil, i18n.Errorf("catalogue GitHub vide")
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	templateCache.mu.Lock()
	templateCache.items = items
	templateCache.fetched = time.Now()
	templateCache.source = "github"
	templateCache.mu.Unlock()
	return items, nil
}

var (
	templateNameRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	templateArgRE  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=.*$`)
	gitURLRE       = regexp.MustCompile(`^(https?://|git@)[^\s]+$`)
	jailTargetRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

func validTemplatePath(name string) bool {
	if !templateNameRE.MatchString(name) {
		return false
	}
	for _, p := range strings.Split(name, "/") {
		if p == "." || p == ".." {
			return false
		}
	}
	return true
}

func parseTemplateArgs(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' || r == ';' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !templateArgRE.MatchString(line) {
			return nil, i18n.Errorf("argument invalide: %q (attendu CLE=valeur)", line)
		}
		key := strings.SplitN(line, "=", 2)[0]
		if seen[key] {
			return nil, i18n.Errorf("argument dupliqué: %s", key)
		}
		seen[key] = true
		out = append(out, line)
	}
	return out, nil
}

func apiBastilleTemplatesGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		catalog, source := currentTemplateCatalog()
		installed := []string{}
		jails := []bastille.Jail{}
		configured := false
		if m, err := bastilleManager(c); err == nil {
			configured = m.Configured()
			if configured {
				installed = m.InstalledTemplates()
				if js, err := m.ListJails(); err == nil {
					jails = js
				}
			}
		}
		writeJSON(w, map[string]any{
			"catalog":    catalog,
			"installed":  installed,
			"jails":      jails,
			"source":     source,
			"configured": configured,
		})
	}
}

func apiBastilleTemplatesRefresh() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := fetchRemoteCatalog()
		if err != nil {
			apiFail(w, r, isJSONRequest(r), "/bastille/templates", err)
			return
		}
		if !isJSONRequest(r) {
			http.Redirect(w, r, "/bastille/templates?ok=refreshed", http.StatusSeeOther)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"catalog": items, "source": "github"}})
	}
}

func apiBastilleTemplatesBootstrap(cfgPath string, jobs *jobManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSONRequest(r), "/bastille/templates", err)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			apiFail(w, r, isJSONRequest(r), "/bastille/templates", err)
			return
		}
		id := jobs.Start("catalogue BastilleBSD", func(out io.Writer) error {
			return m.BootstrapTemplate(bastille.CatalogURL, out)
		})
		if id == "" {
			apiFail(w, r, isJSONRequest(r), "/bastille/templates", i18n.Errorf("impossible de créer le job"))
			return
		}
		if isJSONRequest(r) {
			writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"job": id}})
			return
		}
		http.Redirect(w, r, "/bastille/job/"+id, http.StatusSeeOther)
	}
}

func apiBastilleTemplatesApply(cfgPath string, jobs *jobManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/templates", err)
			return
		}
		if !v.Bool("confirm") {
			apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("confirmation obligatoire: un template exécute des commandes root"))
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/templates", err)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/templates", err)
			return
		}
		target := strings.TrimSpace(v.Get("target"))
		if target == "" || !jailTargetRE.MatchString(target) {
			apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("jail cible invalide: %q", target))
			return
		}
		jails, err := m.ListJails()
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/templates", err)
			return
		}
		found := false
		for _, j := range jails {
			if strings.EqualFold(j.Name, target) {
				found = true
				break
			}
		}
		if !found {
			apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("jail cible inconnue: %s", target))
			return
		}
		args, err := parseTemplateArgs(v.Get("args"))
		if err != nil {
			apiFail(w, r, isJSON, "/bastille/templates", err)
			return
		}
		source := strings.ToLower(strings.TrimSpace(v.Get("source")))
		gitURL := strings.TrimSpace(v.Get("git_url"))
		subpath := strings.TrimSpace(v.Get("subpath"))
		template := strings.TrimSpace(v.Get("template"))
		if source == "" {
			if gitURL != "" {
				source = "git"
			} else {
				source = "catalog"
			}
		}
		var applyName string
		switch source {
		case "catalog":
			if !validTemplatePath(template) {
				apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("template invalide: %q", template))
				return
			}
			applyName = template
		case "git":
			if !gitURLRE.MatchString(gitURL) {
				apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("URL Git invalide: %q", gitURL))
				return
			}
			if subpath != "" {
				if !validTemplatePath(subpath) {
					apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("sous-template invalide: %q", subpath))
					return
				}
				applyName = subpath
			} else {
				applyName = gitURL
			}
		default:
			apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("source inconnue: %q", source))
			return
		}
		id := jobs.Start("template "+applyName+" → "+target, func(out io.Writer) error {
			if source == "git" {
				if subpath != "" {
					if err := m.BootstrapTemplate(gitURL, out); err != nil {
						return err
					}
				}
				return m.ApplyTemplateTo(target, applyName, args, out)
			}
			if bastille.IsBuiltinTemplate(applyName) {
				if err := m.EnsureBuiltinTemplate(applyName); err != nil {
					return err
				}
				return m.ApplyTemplateTo(target, applyName, args, out)
			}
			if !m.TemplateAvailable(applyName) {
				if err := m.BootstrapTemplate(bastille.CatalogURL, out); err != nil {
					return err
				}
			}
			return m.ApplyTemplateTo(target, applyName, args, out)
		})
		if id == "" {
			apiFail(w, r, isJSON, "/bastille/templates", i18n.Errorf("impossible de créer le job"))
			return
		}
		if isJSON {
			writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"job": id, "template": applyName, "target": target}})
			return
		}
		http.Redirect(w, r, "/bastille/job/"+id, http.StatusSeeOther)
	}
}

func registerBastilleTemplatesAPI(mux *http.ServeMux, cfgPath string, jobs *jobManager) {
	mux.HandleFunc("GET /api/v1/bastille/templates", apiBastilleTemplatesGet(cfgPath))
	mux.HandleFunc("POST /api/v1/bastille/templates/refresh", apiBastilleTemplatesRefresh())
	mux.HandleFunc("POST /api/v1/bastille/templates/bootstrap", apiBastilleTemplatesBootstrap(cfgPath, jobs))
	mux.HandleFunc("POST /api/v1/bastille/templates/apply", apiBastilleTemplatesApply(cfgPath, jobs))
}
