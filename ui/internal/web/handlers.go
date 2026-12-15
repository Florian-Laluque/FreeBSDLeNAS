package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/auth"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/nasctl"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/system"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/vmbhyve"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/zfs"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static
var staticFS embed.FS

func templatesFor(lang string) *template.Template {
	lang = i18n.Normalize(lang)
	funcs := template.FuncMap{
		"t": func(msgid string, args ...any) string {
			return i18n.Tf(lang, msgid, args...)
		},
		"lang": func() string { return lang },
		"langName": func(code string) string {
			if name, ok := i18n.LanguageNames[code]; ok {
				return name
			}
			return code
		},
	}
	return template.Must(template.New("").Funcs(funcs).ParseFS(templatesFS, "templates/*.html"))
}

var (
	tpl             = templatesFor(i18n.DefaultLanguage)
	templatesByLang = map[string]*template.Template{
		"en": templatesFor("en"),
		"fr": templatesFor("fr"),
	}
)

func register(mux *http.ServeMux, cfgPath string, sessions *sessionStore, limiter *loginLimiter, jobs *jobManager) {
	if sub, err := fs.Sub(staticFS, "static"); err == nil {
		mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
	}
	mux.HandleFunc("GET /lang/{lang}", langHandler)
	mux.HandleFunc("GET /login", loginPageHandler(cfgPath, sessions))
	mux.HandleFunc("POST /login", loginSubmitHandler(cfgPath, sessions, limiter))
	mux.HandleFunc("POST /logout", logoutHandler(sessions))
	mux.HandleFunc("GET /{$}", dashboardHandler(cfgPath))
	mux.HandleFunc("GET /dashboard", dashboardHandler(cfgPath))
	mux.HandleFunc("GET /setup", setupHandler(cfgPath))
	mux.HandleFunc("POST /setup", setupSaveHandler(cfgPath, sessions))
	mux.HandleFunc("GET /config", configHandler(cfgPath))
	mux.HandleFunc("GET /storage", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/pools", http.StatusFound)
	})
	mux.HandleFunc("GET /disks", storageSectionHandler(cfgPath, "disks"))
	mux.HandleFunc("GET /pools", storageSectionHandler(cfgPath, "pools"))
	mux.HandleFunc("GET /datasets", storageSectionHandler(cfgPath, "datasets"))
	mux.HandleFunc("GET /snapshots", storageSectionHandler(cfgPath, "snapshots"))
	mux.HandleFunc("GET /volumes", storageSectionHandler(cfgPath, "volumes"))
	mux.HandleFunc("GET /storage/import", storageSectionHandler(cfgPath, "import"))
	mux.HandleFunc("GET /shares", sharesRedirectHandler())
	mux.HandleFunc("GET /shares/smb", smbGlobalHandler(cfgPath))
	mux.HandleFunc("GET /shares/smb/shares", sharesHandler(cfgPath))
	mux.HandleFunc("GET /shares/nfs", sharesNFSHandler(cfgPath))
	mux.HandleFunc("GET /accounts", accountsHandler(cfgPath))
	mux.HandleFunc("GET /network", networkHandler(cfgPath))
	mux.HandleFunc("GET /system/cron", cronHandler(cfgPath))
	mux.HandleFunc("GET /system/smart", smartHandler(cfgPath))
	mux.HandleFunc("GET /shares/iscsi", iscsiHandler(cfgPath))
	mux.HandleFunc("GET /vms", vmsHandler(cfgPath))
	mux.HandleFunc("GET /system/slots", slotsHandler(cfgPath))
	mux.HandleFunc("GET /bastille", bastilleHandler(cfgPath))
	mux.HandleFunc("GET /bastille/setup", bastilleSetupHandler(cfgPath))
	mux.HandleFunc("GET /bastille/network", bastilleNetworkHandler(cfgPath))
	mux.HandleFunc("GET /bastille/jails", bastilleJailsHandler(cfgPath))
	mux.HandleFunc("GET /bastille/releases", bastilleReleasesHandler(cfgPath))
	mux.HandleFunc("GET /bastille/jails/{name}/console", bastilleConsoleHandler(cfgPath))
	mux.HandleFunc("GET /bastille/templates", bastilleTemplatesHandler(cfgPath))
	mux.HandleFunc("GET /bastille/job/{id}", bastilleJobHandler(jobs))
	mux.HandleFunc("POST /bastille/bootstrap", bastilleBootstrapHandler(cfgPath, jobs))
	mux.HandleFunc("POST /config", saveHandler(cfgPath))
	mux.HandleFunc("POST /config/revert", revertHandler(cfgPath))
	mux.HandleFunc("GET /config/download", downloadHandler(cfgPath))
	registerAPI(mux, cfgPath, sessions, limiter, jobs)
}

type serviceRow struct {
	Name  string
	State string
}

type statusData struct {
	Hostname string
	Pool     string
	Jails    int
	Services []serviceRow
}

func state(v bool) string {
	if v {
		return "actif"
	}
	return "arrêté"
}

type dashboardPage struct {
	system.Info
	SmartAlerts []zfs.SmartAlert
}

func dashboardHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !configExists(cfgPath) {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		st, _ := nasctl.ReadSmartState()
		render(w, r, "dashboard.html", dashboardPage{Info: system.Collect(cfgPath), SmartAlerts: st.Alerts})
	}
}

// vmsHandler affiche les VM bhyve, leur état et les actions.
func vmsHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		available := false
		reason := "vm-bhyve non configuré"
		list := ""
		if m, err := vmbhyve.New(c); err == nil {
			available, reason = m.Available()
			if available {
				list, _ = m.List()
			}
		} else {
			reason = err.Error()
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Opération appliquée."
		}
		var datasets []string
		for _, p := range c.Storage.Pools {
			for _, d := range p.Datasets {
				datasets = append(datasets, d.Name)
			}
		}
		var ifaces []string
		for _, i := range listInterfaces() {
			ifaces = append(ifaces, i.Name)
		}
		render(w, r, "vms.html", struct {
			VMs        config.VMs
			Available  bool
			Reason     string
			List       string
			Message    string
			Datasets   []string
			Interfaces []string
		}{c.VMs, available, reason, list, msg, datasets, ifaces})
	}
}

// iscsiHandler affiche les cibles iSCSI et les zvols disponibles.
func iscsiHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		var volumes []string
		if pools, err := zfs.PoolsInfo(); err == nil {
			for _, p := range pools {
				for _, v := range p.Volumes {
					volumes = append(volumes, v.Name)
				}
			}
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Cible enregistrée ; ctld redémarré."
		}
		render(w, r, "iscsi.html", struct {
			ISCSI   config.ISCSI
			Volumes []string
			Message string
		}{c.Services.ISCSI, volumes, msg})
	}
}

// slotsHandler affiche l'état des slots système A/B et les actions update.
func slotsHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Opération appliquée ; redémarrer pour booter sur le slot choisi."
		}
		active, slots, err := nasctl.SlotsInfo()
		errText := ""
		if err != nil {
			errText = err.Error()
		}
		render(w, r, "slots.html", struct {
			Active  string
			Slots   []nasctl.SlotState
			Message string
			Error   string
		}{active, slots, msg, errText})
	}
}

// smartHandler affiche l'état SMART, les alertes et la configuration.
func smartHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		st, err := nasctl.ReadSmartState()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Contrôle SMART exécuté."
		}
		render(w, r, "smart.html", struct {
			Config  config.SmartConfig
			State   nasctl.SmartState
			Message string
		}{c.System.Smart, st, msg})
	}
}

func jsonError(w http.ResponseWriter, err error, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func apiStatusHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"config_present": configExists(cfgPath),
			"hostname":       c.System.Hostname,
			"pools":          poolNames(c.Storage),
			"services": map[string]bool{
				"ssh":   c.Services.SSH.Enable,
				"nfs":   c.Services.NFS.Enable,
				"smb":   c.Services.SMB.Enable,
				"iscsi": c.Services.ISCSI.Enable,
				"ui":    c.Services.UI.Enable,
			},
		})
	}
}

func poolNames(s config.Storage) []string {
	names := make([]string, 0, len(s.Pools))
	for _, p := range s.Pools {
		names = append(names, p.Name)
	}
	if s.Pool != "" && len(names) == 0 {
		names = append(names, s.Pool)
	}
	if len(names) == 0 {
		return []string{"—"}
	}
	return names
}

func configExists(cfgPath string) bool {
	_, err := os.Stat(cfgPath)
	return err == nil
}

func statusHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !configExists(cfgPath) {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		c, err := config.Load(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		data := statusData{
			Hostname: c.System.Hostname,
			Pool:     strings.Join(poolNames(c.Storage), ", "),
			Jails:    len(c.Jails.Entries),
			Services: []serviceRow{
				{"SSH/SFTP", state(c.Services.SSH.Enable)},
				{"NFS", state(c.Services.NFS.Enable)},
				{"SMB", state(c.Services.SMB.Enable)},
				{"iSCSI", state(c.Services.ISCSI.Enable)},
				{"UI", state(c.Services.UI.Enable)},
			},
		}
		render(w, r, "status.html", data)
	}
}

func setupHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if configExists(cfgPath) {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		render(w, r, "setup.html", nil)
	}
}

func setupSaveHandler(cfgPath string, sessions *sessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if configExists(cfgPath) {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		password := r.PostForm.Get("password")
		if len(password) < 8 {
			http.Error(w, tr(r, "mot de passe trop court (8 caractères minimum)"), http.StatusBadRequest)
			return
		}
		if password != r.PostForm.Get("confirm") {
			http.Error(w, tr(r, "les mots de passe ne correspondent pas"), http.StatusBadRequest)
			return
		}
		hash, err := auth.Hash(password)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		c := config.Default()
		c.System.AdminPasswordHash = hash
		data, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := nasctl.Write(cfgPath, data); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		token, expires, err := sessions.Create()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		setSessionCookie(w, token, expires, sessions.ttl)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

func configHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !configExists(cfgPath) {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		b, err := os.ReadFile(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		render(w, r, "config.html", struct{ Content string }{Content: string(b)})
	}
}

func saveHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		data := body
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			form, err := url.ParseQuery(string(body))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if v := form.Get("config"); v != "" {
				data = []byte(v)
			}
		}
		if err := nasctl.Write(cfgPath, data); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("HX-Redirect", "/")
		w.WriteHeader(http.StatusNoContent)
	}
}

func revertHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(cfgPath + ".prev")
		if err != nil {
			http.Error(w, tr(r, "pas de configuration précédente: ")+err.Error(), http.StatusBadRequest)
			return
		}
		if err := nasctl.Write(cfgPath, b); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("HX-Redirect", "/config")
		w.WriteHeader(http.StatusNoContent)
	}
}

func downloadHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="config.json"`)
		w.Header().Set("Content-Type", "application/json")
		http.ServeFile(w, r, cfgPath)
	}
}

// loadConfig renvoie la configuration courante ou le profil premier boot.
func loadConfig(cfgPath string) (*config.Config, error) {
	return config.LoadOrDefault(cfgPath)
}

// saveConfig réécrit config.json via cfg-write (mount RW, .prev, rename, sync).
func saveConfig(cfgPath string, c *config.Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return nasctl.Write(cfgPath, data)
}

func mutateConfig(w http.ResponseWriter, r *http.Request, cfgPath, redirect string, fn func(*config.Config) error) {
	c, err := loadConfig(cfgPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := fn(c); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := saveConfig(cfgPath, c); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

func networkHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		message := ""
		switch r.URL.Query().Get("result") {
		case "saved":
			message = "Configuration enregistrée. Appliquez-la maintenant ou redémarrez pour l'activer."
		case "applied":
			message = "Configuration réseau appliquée."
		}
		render(w, r, "network.html", struct {
			Network    config.Network
			Interfaces []interfaceInfo
			Message    string
		}{c.Network, listInterfaces(), message})
	}
}

type declaredPoolView struct {
	Name       string
	Mountpoint string
	Imported   bool
	Datasets   int
}

type snapshotPolicyView struct {
	Name   string
	Policy config.SnapshotPolicy
}

type storagePage struct {
	Pools      []zfs.PoolInfo
	Snapshots  []snapshotPolicyView
	Disks      []zfs.DiskInfo
	Importable []zfs.DetectedPool
	Imported   []zfs.DetectedPool
	Declared   []declaredPoolView
	Message    string
	EmptyDisks int
	UsedDisks  int
	BootDisks  int
	HasEmpty   bool
}

// storageSectionHandler rend une page par fonction du stockage : disques,
// pools, datasets, snapshots, volumes, import. Chaque page ne collecte que ce
// dont elle a besoin, sauf pools qui a aussi besoin des disques pour créer un
// pool.
func storageSectionHandler(cfgPath, section string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		data := storagePage{}
		if r.URL.Query().Get("ok") != "" {
			data.Message = "Opération appliquée."
		}
		switch section {
		case "disks":
			data.Disks, _ = zfs.DisksInfo()
			fillDiskCounts(&data)
		case "pools":
			data.Pools, _ = zfs.PoolsInfo()
			data.Disks, _ = zfs.DisksInfo()
			fillDiskCounts(&data)
			imported := map[string]bool{}
			for _, p := range data.Pools {
				imported[p.Name] = true
			}
			fillDeclaredPools(&data, c, imported)
		case "datasets":
			data.Pools, _ = zfs.PoolsInfo()
		case "snapshots":
			data.Pools, _ = zfs.PoolsInfo()
			fillSnapshotPolicies(&data, c)
		case "volumes":
			data.Pools, _ = zfs.PoolsInfo()
		case "import":
			detected, _ := zfs.Detected()
			for _, d := range detected {
				if d.Action == "déjà importé" {
					data.Imported = append(data.Imported, d)
				} else {
					data.Importable = append(data.Importable, d)
				}
			}
		}
		render(w, r, section+".html", data)
	}
}

func fillDiskCounts(d *storagePage) {
	for _, disk := range d.Disks {
		switch disk.State {
		case zfs.StateEmpty, zfs.StateEmptyZFSPartition:
			d.EmptyDisks++
			d.HasEmpty = true
		case zfs.StateBoot:
			d.BootDisks++
		default:
			d.UsedDisks++
		}
	}
}

func fillDeclaredPools(d *storagePage, c *config.Config, imported map[string]bool) {
	seen := map[string]bool{}
	for _, p := range c.Storage.Pools {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		d.Declared = append(d.Declared, declaredPoolView{
			Name: p.Name, Mountpoint: p.Mountpoint, Imported: imported[p.Name], Datasets: len(p.Datasets),
		})
	}
	if c.Storage.Pool != "" && !seen[c.Storage.Pool] {
		d.Declared = append(d.Declared, declaredPoolView{
			Name: c.Storage.Pool, Mountpoint: "/mnt/" + c.Storage.Pool, Imported: imported[c.Storage.Pool],
		})
	}
}

func fillSnapshotPolicies(d *storagePage, c *config.Config) {
	for _, p := range c.Storage.Pools {
		for _, ds := range p.Datasets {
			if ds.Snapshot.Enabled || ds.Snapshot.EveryHours != 0 || ds.Snapshot.Keep != 0 || ds.Snapshot.Prefix != "" {
				d.Snapshots = append(d.Snapshots, snapshotPolicyView{Name: ds.Name, Policy: ds.Snapshot})
			}
		}
	}
}

// cronHandler affiche les tâches déclarées et le formulaire d'ajout.
func cronHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Tâche enregistrée ; /etc/cron.d/nas est régénéré."
		}
		render(w, r, "cron.html", struct {
			Jobs    []config.CronJob
			Message string
		}{c.System.Cron, msg})
	}
}

func poolAddHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/storage", func(c *config.Config) error {
			return addPool(c, r.PostForm.Get("name"))
		})
	}
}

func poolDeleteHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/storage", func(c *config.Config) error {
			removePool(c, r.PostForm.Get("name"))
			return nil
		})
	}
}

func datasetAddHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/storage", func(c *config.Config) error {
			return addDataset(c, r.PostForm.Get("pool"), r.PostForm.Get("name"), r.PostForm.Get("mountpoint"))
		})
	}
}

func datasetDeleteHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/storage", func(c *config.Config) error {
			removeDataset(c, r.PostForm.Get("pool"), r.PostForm.Get("name"))
			return nil
		})
	}
}

type smbShareView struct {
	config.SMShare
	HostPath string
}

type smbGlobalPage struct {
	SMB     config.SMB
	Message string
}

type sharesPage struct {
	Shares    []smbShareView
	NewShare  smbShareView
	HostPaths []string
	Users     []string
	Groups    []string
	Message   string
}

type nfsPage struct {
	NFS       config.NFS
	HostPaths []string
	Message   string
}

func shareContext(c *config.Config) (paths, users, groups []string) {
	seenPath := map[string]bool{}
	addPath := func(p string) {
		if p == "" || seenPath[p] {
			return
		}
		seenPath[p] = true
		paths = append(paths, p)
	}
	for _, pool := range c.Storage.Pools {
		mp := pool.Mountpoint
		if mp == "" {
			mp = "/mnt/" + pool.Name
		}
		addPath(mp)
		for _, d := range pool.Datasets {
			dmp := d.Mountpoint
			if dmp == "" {
				dmp = "/mnt/" + d.Name
			}
			addPath(dmp)
		}
	}
	for _, u := range c.Accounts.Users {
		users = append(users, u.Name)
	}
	if c.Accounts.Group != "" {
		groups = append(groups, c.Accounts.Group)
	}
	if c.Accounts.SFTPGroup != "" {
		groups = append(groups, c.Accounts.SFTPGroup)
	}
	return paths, users, groups
}

func sharesRedirectHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/shares/smb", http.StatusFound)
	}
}

func smbGlobalHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Configuration Samba appliquée et service redémarré."
		}
		render(w, r, "shares_smb_global.html", smbGlobalPage{SMB: c.Services.SMB, Message: msg})
	}
}

func sharesHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		paths, users, groups := shareContext(c)
		data := sharesPage{HostPaths: paths, Users: users, Groups: groups}
		if r.URL.Query().Get("ok") != "" {
			data.Message = "Partage SMB appliqué."
		}
		for _, s := range c.Services.SMB.Shares {
			data.Shares = append(data.Shares, smbShareView{SMShare: s, HostPath: s.HostPath()})
		}
		render(w, r, "shares_smb.html", data)
	}
}

func accountsHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		paths, _, _ := shareContext(c)
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Comptes enregistrés et appliqués."
		}
		render(w, r, "accounts.html", struct {
			Accounts  config.Accounts
			HostPaths []string
			Message   string
		}{c.Accounts, paths, msg})
	}
}

func sharesNFSHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		paths, _, _ := shareContext(c)
		msg := ""
		if r.URL.Query().Get("ok") != "" {
			msg = "Export NFS appliqué."
		}
		render(w, r, "shares_nfs.html", nfsPage{NFS: c.Services.NFS, HostPaths: paths, Message: msg})
	}
}

func smbAddHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/shares/smb/shares", func(c *config.Config) error {
			return addSMBShare(c, r.PostForm.Get("name"), r.PostForm.Get("path"), r.PostForm.Get("readonly") == "on")
		})
	}
}

func smbDeleteHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/shares/smb/shares", func(c *config.Config) error {
			removeSMBShare(c, r.PostForm.Get("name"))
			return nil
		})
	}
}

func nfsAddHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/shares/nfs", func(c *config.Config) error {
			return addNFSExport(c, r.PostForm.Get("path"), r.PostForm.Get("clients"), r.PostForm.Get("options"))
		})
	}
}

func nfsDeleteHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mutateConfig(w, r, cfgPath, "/shares/nfs", func(c *config.Config) error {
			removeNFSExport(c, r.PostForm.Get("path"))
			return nil
		})
	}
}

func render(w http.ResponseWriter, r *http.Request, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	lang := langFromRequest(r)
	t := templatesByLang[lang]
	if t == nil {
		t = tpl
	}
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		fmt.Fprintf(os.Stderr, "template %s: %v\n", name, err)
	}
}
