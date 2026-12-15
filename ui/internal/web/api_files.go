package web

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

// browseBase est la seule racine exposée par le navigateur de répertoires.
// Une variable (et non une constante) permet aux tests d'utiliser un répertoire
// temporaire sans jamais exposer l'arborescence système.
var browseBase = "/mnt"

type browseRoot struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

type browseEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type browseResponse struct {
	Path    string        `json:"path"`
	Parent  string        `json:"parent,omitempty"`
	Roots   []browseRoot  `json:"roots"`
	Entries []browseEntry `json:"entries"`
}

func withinBrowseBase(p string) bool {
	base := filepath.Clean(browseBase)
	p = filepath.Clean(p)
	return p == base || strings.HasPrefix(p, base+string(os.PathSeparator))
}

// declaredMountpoints renvoie les montpoints déclarés dans la configuration,
// normalisés sous /mnt (décision 16). Les entrées hors de /mnt sont ignorées.
func declaredMountpoints(c *config.Config) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(c.Storage.Pools))
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(browseBase, p)
		}
		p = filepath.Clean(p)
		if !withinBrowseBase(p) || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	if c.Storage.Pool != "" {
		add(filepath.Join(browseBase, c.Storage.Pool))
	}
	for _, pool := range c.Storage.Pools {
		mp := pool.Mountpoint
		if mp == "" {
			mp = filepath.Join(browseBase, pool.Name)
		}
		add(mp)
		for _, d := range pool.Datasets {
			dmp := d.Mountpoint
			if dmp == "" {
				dmp = filepath.Join(browseBase, d.Name)
			}
			add(dmp)
		}
	}
	sort.Strings(out)
	return out
}

func browseRoots(c *config.Config) []browseRoot {
	base := filepath.Clean(browseBase)
	roots := []browseRoot{{Path: base, Label: base}}
	seen := map[string]bool{base: true}
	for _, p := range declaredMountpoints(c) {
		real, err := resolveBrowsePath(p)
		if err != nil || seen[real] {
			continue
		}
		seen[real] = true
		label := strings.TrimPrefix(real, base+string(os.PathSeparator))
		if label == "" {
			label = real
		}
		roots = append(roots, browseRoot{Path: real, Label: label})
	}
	return roots
}

// resolveBrowsePath valide un chemin demandé : absolu, sous /mnt, existant et
// réellement sous /mnt après résolution des liens symboliques.
func resolveBrowsePath(raw string) (string, error) {
	base := filepath.Clean(browseBase)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = base
	}
	if !filepath.IsAbs(raw) {
		return "", i18n.Errorf("chemin absolu requis: %q", raw)
	}
	clean := filepath.Clean(raw)
	if !withinBrowseBase(clean) {
		return "", i18n.Errorf("chemin hors de %s refusé: %q", base, raw)
	}
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", i18n.Errorf("répertoire introuvable: %q", raw)
	}
	if !withinBrowseBase(real) {
		return "", i18n.Errorf("lien symbolique hors de %s refusé: %q", base, raw)
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", i18n.Errorf("répertoire introuvable: %q", raw)
	}
	return real, nil
}

func browseDirectory(c *config.Config, raw string) (browseResponse, error) {
	path, err := resolveBrowsePath(raw)
	if err != nil {
		return browseResponse{}, err
	}
	base := filepath.Clean(browseBase)
	resp := browseResponse{
		Path:    path,
		Roots:   browseRoots(c),
		Entries: []browseEntry{},
	}
	if path != base {
		parent := filepath.Dir(path)
		if withinBrowseBase(parent) {
			resp.Parent = parent
		}
	}
	items, err := os.ReadDir(path)
	if err != nil {
		return browseResponse{}, i18n.Errorf("lecture de %s impossible: %w", path, err)
	}
	for _, item := range items {
		if !item.IsDir() {
			continue
		}
		name := item.Name()
		// Les répertoires cachés (.zfs, .recycle…) ne sont pas proposés comme
		// destination de partage.
		if strings.HasPrefix(name, ".") {
			continue
		}
		resp.Entries = append(resp.Entries, browseEntry{Name: name, Path: filepath.Join(path, name)})
	}
	return resp, nil
}

func apiFilesBrowse(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		resp, err := browseDirectory(c, r.URL.Query().Get("path"))
		if err != nil {
			jsonError(w, err, http.StatusBadRequest)
			return
		}
		writeJSON(w, resp)
	}
}
