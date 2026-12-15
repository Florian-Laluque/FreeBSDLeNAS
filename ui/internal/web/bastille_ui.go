package web

import (
	"io"
	"net/http"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/bastille"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

type bastillePage struct {
	Status   bastilleStatus
	Message  string
	Datasets []string
	Pools    []string
	Release  string
}

func bastilleDatasets(c *config.Config) []string {
	var out []string
	for _, p := range c.Storage.Pools {
		for _, d := range p.Datasets {
			out = append(out, d.Name)
		}
	}
	return out
}

func bastillePools(c *config.Config) []string {
	out := make([]string, 0, len(c.Storage.Pools))
	for _, p := range c.Storage.Pools {
		out = append(out, p.Name)
	}
	return out
}

func bastilleRelease(c *config.Config) string {
	if c.Jails.Release != "" {
		return c.Jails.Release
	}
	return "15.2-RELEASE"
}

func bastilleData(c *config.Config, message string) bastillePage {
	return bastillePage{
		Status:   collectBastilleStatus(c),
		Message:  message,
		Datasets: bastilleDatasets(c),
		Pools:    bastillePools(c),
		Release:  bastilleRelease(c),
	}
}

func bastilleHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Configuration Bastille enregistrée."
		}
		render(w, r, "bastille.html", bastilleData(c, msg))
	}
}

func bastilleSetupHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		render(w, r, "bastille_setup.html", bastilleData(c, ""))
	}
}

type templateView struct {
	bastille.TemplateInfo
	Installed bool
}

func bastilleTemplatesHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		st := collectBastilleStatus(c)
		installed := []string{}
		jails := []bastille.Jail{}
		if m, err := bastilleManager(c); err == nil && m.Configured() {
			installed = m.InstalledTemplates()
			if js, err := m.ListJails(); err == nil {
				jails = js
			}
		}
		installedSet := map[string]bool{}
		for _, name := range installed {
			installedSet[name] = true
		}
		catalog, source := currentTemplateCatalog()
		views := make([]templateView, 0, len(catalog))
		for _, t := range catalog {
			views = append(views, templateView{TemplateInfo: t, Installed: installedSet[t.Name]})
		}
		message := ""
		if r.URL.Query().Get("ok") != "" {
			message = "Catalogue rafraîchi."
		}
		render(w, r, "bastille_templates.html", struct {
			Status    bastilleStatus
			Catalog   []templateView
			Installed []string
			Jails     []bastille.Jail
			Source    string
			Message   string
		}{st, views, installed, jails, source, message})
	}
}

func bastilleNetworkHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Configuration réseau enregistrée et jails redémarrées."
		}
		render(w, r, "bastille_network.html", struct {
			Jails   config.Jails
			Status  bastilleStatus
			Message string
		}{c.Jails, collectBastilleStatus(c), msg})
	}
}

func bastilleJailsHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Opération appliquée."
		}
		st := collectBastilleStatus(c)
		render(w, r, "bastille_jails.html", struct {
			Jails     config.Jails
			Status    bastilleStatus
			Releases  []string
			Templates []string
			Message   string
		}{c.Jails, st, st.Releases, st.Templates, msg})
	}
}

// bastilleReleasesHandler gère uniquement les releases (une page, une fonction).
func bastilleReleasesHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Opération sur les releases appliquée."
		}
		render(w, r, "bastille_releases.html", bastilleData(c, msg))
	}
}

func bastilleConsoleHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		data := struct {
			Name  string
			Error string
		}{Name: name}
		if !jailTargetRE.MatchString(name) {
			http.Error(w, tr(r, "nom de jail invalide"), http.StatusBadRequest)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			data.Error = err.Error()
			render(w, r, "bastille_console.html", data)
			return
		}
		j, found, err := findJail(m, name)
		if err != nil {
			data.Error = err.Error()
		} else if !found {
			data.Error = tr(r, "Jail inconnue : ") + name
		} else if !jailRunning(j.State) {
			data.Error = tr(r, "La jail n'est pas démarrée. Démarrez-la avant d'ouvrir une console.")
		}
		render(w, r, "bastille_console.html", data)
	}
}

func bastilleJobHandler(jobs *jobManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		j, ok := jobs.Get(r.PathValue("id"))
		if !ok {
			http.Error(w, tr(r, "job inconnu"), http.StatusNotFound)
			return
		}
		render(w, r, "bastille_job.html", j)
	}
}

func bastilleBootstrapHandler(cfgPath string, jobs *jobManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		release := strings.TrimSpace(r.PostForm.Get("release"))
		if release == "" {
			release = c.Jails.Release
		}
		if release == "" {
			http.Error(w, tr(r, "release requise"), http.StatusBadRequest)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		id := jobs.Start("bootstrap "+release, func(out io.Writer) error {
			return m.Bootstrap(release, r.PostForm.Get("pkgbase") != "", out)
		})
		if id == "" {
			http.Error(w, tr(r, "impossible de créer le job"), http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/bastille/job/"+id, http.StatusSeeOther)
	}
}
