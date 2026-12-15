// Package bastille pilote BastilleBSD. Toute la configuration et les données
// (releases, templates, jails, logs) vivent sur le pool de données ; le root
// RAM ne contient que le binaire et les scripts.
package bastille

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

type Manager struct {
	Config     *config.Config
	Bin        string
	Prefix     string
	ConfPath   string
	Dataset    string
	Pool       string
	ZFSPrefix  string
	Mountpoint string
}

func New(c *config.Config) (*Manager, error) {
	dataset := c.Jails.EffectiveDataset(c.Storage)
	if dataset == "" {
		return nil, fmt.Errorf("aucun dataset Bastille configuré (jails.dataset ou storage.jails_dataset)")
	}
	mp, ok := c.Jails.DatasetMountpoint(c.Storage)
	if !ok {
		return nil, fmt.Errorf("dataset Bastille non déclaré dans storage.pools: %s", dataset)
	}
	prefix, _ := c.Jails.BastillePrefix(c.Storage)
	zfsDataset, _ := c.Jails.ZFSDataset(c.Storage)
	pool := strings.SplitN(dataset, "/", 2)[0]
	zfsPrefix := strings.TrimPrefix(zfsDataset, pool+"/")
	bin := "bastille"
	if _, err := os.Stat("/usr/local/bin/bastille"); err == nil {
		// Les rc.d n'ont pas /usr/local/bin dans PATH.
		bin = "/usr/local/bin/bastille"
	}
	return &Manager{
		Config:     c,
		Bin:        bin,
		Prefix:     prefix,
		ConfPath:   filepath.Join(prefix, "bastille.conf"),
		Dataset:    zfsDataset,
		Pool:       pool,
		ZFSPrefix:  zfsPrefix,
		Mountpoint: mp,
	}, nil
}

func (m *Manager) Installed() bool {
	_, err := exec.LookPath(m.Bin)
	return err == nil
}

func (m *Manager) Configured() bool {
	_, err := os.Stat(m.ConfPath)
	return err == nil
}

func (m *Manager) env() []string {
	return append(os.Environ(), "BASTILLE_CONFIG="+m.ConfPath)
}

func (m *Manager) output(args ...string) (string, error) {
	cmd := exec.Command(m.Bin, args...)
	cmd.Env = m.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("bastille %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}

func (m *Manager) stream(out io.Writer, args ...string) error {
	cmd := exec.Command(m.Bin, args...)
	cmd.Env = m.env()
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("bastille %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// EnsurePrefix monte le dataset Bastille, ou le crée si le parent existe.
func (m *Manager) EnsurePrefix() error {
	out, err := exec.Command("zfs", "list", "-H", "-o", "name", m.Dataset).CombinedOutput()
	if err != nil {
		// Le dataset Bastille n'existe pas encore : le créer sous le parent.
		if _, err := exec.Command("zfs", "list", "-H", "-o", "name", m.Config.Jails.EffectiveDataset(m.Config.Storage)).CombinedOutput(); err != nil {
			return fmt.Errorf("dataset parent absent: %s", m.Config.Jails.EffectiveDataset(m.Config.Storage))
		}
		create := exec.Command("zfs", "create", "-o", "mountpoint="+m.Prefix, m.Dataset)
		if cout, err := create.CombinedOutput(); err != nil {
			return fmt.Errorf("création dataset Bastille %s: %s: %w", m.Dataset, strings.TrimSpace(string(cout)), err)
		}
	} else {
		_ = out
		// -R monte le préfixe et les datasets de jails/releases.
		if mout, err := exec.Command("zfs", "mount", "-R", m.Dataset).CombinedOutput(); err != nil {
			if !strings.Contains(string(mout), "filesystem already mounted") &&
				!strings.Contains(string(mout), "already mounted") {
				return fmt.Errorf("montage Bastille %s: %s: %w", m.Dataset, strings.TrimSpace(string(mout)), err)
			}
		}
	}
	if err := os.MkdirAll(m.Prefix, 0o750); err != nil {
		return fmt.Errorf("création %s: %w", m.Prefix, err)
	}
	if err := os.Chmod(m.Prefix, 0o750); err != nil {
		return fmt.Errorf("chmod %s: %w", m.Prefix, err)
	}
	return nil
}

// Sync écrit bastille.conf sur le disque data (pas de symlink dans /usr/local,
// qui est en lecture seule dans l'image).
func (m *Manager) Sync() error {
	if !m.Installed() {
		return fmt.Errorf("binaire bastille absent de l'image")
	}
	if err := m.EnsurePrefix(); err != nil {
		return err
	}
	data := []byte(RenderConf(m))
	tmp := m.ConfPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return fmt.Errorf("écriture %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, m.ConfPath); err != nil {
		return fmt.Errorf("rename %s: %w", m.ConfPath, err)
	}
	return m.SyncMounts()
}

// SyncMounts écrit les montages déclarés dans le fstab de chaque jail et
// retire ceux qu'on gérait précédemment. Bastille applique ce fstab à chaque
// démarrage de la jail, y compris au reboot de l'hôte.
func (m *Manager) SyncMounts() error {
	for _, e := range m.Config.Jails.Entries {
		if err := m.syncJailMounts(e); err != nil {
			return fmt.Errorf("mounts %s: %w", e.Name, err)
		}
	}
	return nil
}

func (m *Manager) syncJailMounts(e config.JailEntry) error {
	jailDir := filepath.Join(m.Prefix, "jails", e.Name)
	if _, err := os.Stat(jailDir); err != nil {
		if os.IsNotExist(err) {
			return nil // jail pas encore créée : le prochain sync s'en occupe
		}
		return err
	}
	root := filepath.Join(jailDir, "root")
	fstab := filepath.Join(jailDir, "fstab")
	sidecar := filepath.Join(jailDir, "nas-mounts")

	var desired []string
	for _, mnt := range e.Mounts {
		opts := "rw"
		if mnt.ReadOnly {
			opts = "ro"
		}
		target := filepath.Join(root, mnt.Target)
		// Bastille monte le fstab tel quel : le point de montage doit exister
		// dans la jail, sinon `bastille start` échoue.
		if err := os.MkdirAll(target, 0o755); err != nil {
			return fmt.Errorf("création %s: %w", target, err)
		}
		desired = append(desired, fmt.Sprintf("%s %s nullfs %s 0 0", mnt.Source, target, opts))
	}

	managed := map[string]bool{}
	for _, line := range readLines(sidecar) {
		managed[line] = true
	}
	var out []string
	present := map[string]bool{}
	for _, line := range readLines(fstab) {
		if managed[line] {
			continue
		}
		out = append(out, line)
		present[line] = true
	}
	for _, line := range desired {
		if !present[line] {
			out = append(out, line)
			present[line] = true
		}
	}
	if err := os.MkdirAll(filepath.Dir(fstab), 0o750); err != nil {
		return err
	}
	content := strings.Join(out, "\n")
	if content != "" {
		content += "\n"
	}
	if err := os.WriteFile(fstab, []byte(content), 0o644); err != nil {
		return fmt.Errorf("écriture %s: %w", fstab, err)
	}
	side := strings.Join(desired, "\n")
	if side != "" {
		side += "\n"
	}
	return os.WriteFile(sidecar, []byte(side), 0o644)
}

func readLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func RenderConf(m *Manager) string {
	c := m.Config
	j := c.Jails
	n := j.Network
	archives := j.BootstrapArchives
	if archives == "" {
		archives = "base"
	}
	pkgbase := j.PkgbaseSet
	if pkgbase == "" {
		pkgbase = "base-jail"
	}
	url := j.URL
	if url == "" {
		url = "http://ftp.freebsd.org/pub/FreeBSD/releases/"
	}
	vnetType := n.VnetType
	if vnetType == "" {
		vnetType = "if_bridge"
	}
	pfExt := n.PFExtIf
	if pfExt == "" {
		pfExt = "ext_if"
	}
	pfTable := n.PFTable
	if pfTable == "" {
		pfTable = "jails"
	}
	loopback := n.Loopback
	shared := n.Shared
	if n.EffectiveMode() == "loopback" {
		loopback = n.EffectiveLoopback()
		shared = ""
	}
	if n.EffectiveMode() == "shared" {
		loopback = ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Généré par nasctl bastille-sync — ne pas éditer à la main.\n")
	fmt.Fprintf(&b, "bastille_prefix=\"%s\"\n", m.Prefix)
	fmt.Fprintf(&b, "bastille_backupsdir=\"${bastille_prefix}/backups\"\n")
	fmt.Fprintf(&b, "bastille_cachedir=\"${bastille_prefix}/cache\"\n")
	fmt.Fprintf(&b, "bastille_jailsdir=\"${bastille_prefix}/jails\"\n")
	fmt.Fprintf(&b, "bastille_releasesdir=\"${bastille_prefix}/releases\"\n")
	fmt.Fprintf(&b, "bastille_templatesdir=\"${bastille_prefix}/templates\"\n")
	fmt.Fprintf(&b, "bastille_logsdir=\"${bastille_prefix}/logs\"\n")
	b.WriteString("bastille_pf_conf=\"/etc/pf.conf\"\n")
	b.WriteString("bastille_sharedir=\"/usr/local/share/bastille\"\n")
	fmt.Fprintf(&b, "bastille_bootstrap_archives=\"%s\"\n", archives)
	fmt.Fprintf(&b, "bastille_pkgbase_packages=\"%s\"\n", pkgbase)
	b.WriteString("bastille_tzdata=\"\"\n")
	b.WriteString("bastille_resolv_conf=\"/etc/resolv.conf\"\n")
	fmt.Fprintf(&b, "bastille_url_freebsd=\"%s\"\n", url)
	b.WriteString("bastille_url_hardenedbsd=\"https://installers.hardenedbsd.org/pub/\"\n")
	b.WriteString("bastille_url_midnightbsd=\"https://www.midnightbsd.org/ftp/MidnightBSD/releases/\"\n")
	b.WriteString("bastille_zfs_enable=\"YES\"\n")
	fmt.Fprintf(&b, "bastille_zfs_zpool=\"%s\"\n", m.Pool)
	fmt.Fprintf(&b, "bastille_zfs_prefix=\"%s\"\n", m.ZFSPrefix)
	b.WriteString("bastille_zfs_options=\"-o compress=on -o atime=off\"\n")
	b.WriteString("bastille_compress_xz_options=\"-0 -v\"\n")
	b.WriteString("bastille_decompress_xz_options=\"-c -d -v\"\n")
	b.WriteString("bastille_compress_gz_options=\"-1 -v\"\n")
	b.WriteString("bastille_decompress_gz_options=\"-k -d -c -v\"\n")
	b.WriteString("bastille_compress_zst_options=\"-3 -v\"\n")
	b.WriteString("bastille_decompress_zst_options=\"-k -d -c -v\"\n")
	b.WriteString("bastille_export_options=\"\"\n")
	fmt.Fprintf(&b, "bastille_network_vnet_type=\"%s\"\n", vnetType)
	fmt.Fprintf(&b, "bastille_network_loopback=\"%s\"\n", loopback)
	fmt.Fprintf(&b, "bastille_network_pf_ext_if=\"%s\"\n", pfExt)
	fmt.Fprintf(&b, "bastille_network_pf_table=\"%s\"\n", pfTable)
	fmt.Fprintf(&b, "bastille_network_shared=\"%s\"\n", shared)
	fmt.Fprintf(&b, "bastille_network_gateway=\"%s\"\n", n.Gateway)
	fmt.Fprintf(&b, "bastille_network_gateway6=\"%s\"\n", n.Gateway6)
	b.WriteString("bastille_template_base=\"default/base\"\n")
	b.WriteString("bastille_template_empty=\"default/empty\"\n")
	b.WriteString("bastille_template_thick=\"default/thick\"\n")
	b.WriteString("bastille_template_clone=\"default/clone\"\n")
	b.WriteString("bastille_template_thin=\"default/thin\"\n")
	b.WriteString("bastille_template_vnet=\"default/vnet\"\n")
	b.WriteString("bastille_template_vlan=\"default/vlan\"\n")
	b.WriteString("bastille_monitor_cron_path=\"/usr/local/etc/cron.d/bastille-monitor\"\n")
	b.WriteString("bastille_monitor_cron=\"*/5 * * * * root /usr/local/bin/bastille monitor ALL >/dev/null 2>&1\"\n")
	b.WriteString("bastille_monitor_logfile=\"${bastille_logsdir}/monitor.log\"\n")
	b.WriteString("bastille_monitor_module=\"\"\n")
	b.WriteString("bastille_monitor_url=\"\"\n")
	return b.String()
}

func (m *Manager) ListReleases() []string {
	entries, err := os.ReadDir(filepath.Join(m.Prefix, "releases"))
	if err != nil {
		return []string{}
	}
	res := []string{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			res = append(res, e.Name())
		}
	}
	sort.Strings(res)
	return res
}

func (m *Manager) ListTemplates() []string {
	entries, err := os.ReadDir(filepath.Join(m.Prefix, "templates"))
	if err != nil {
		return []string{}
	}
	res := []string{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			res = append(res, e.Name())
		}
	}
	sort.Strings(res)
	return res
}

type Jail struct {
	JID            string `json:"JID"`
	Name           string `json:"Name"`
	Boot           string `json:"Boot"`
	Prio           string `json:"Prio"`
	State          string `json:"State"`
	Type           string `json:"Type"`
	IP             string `json:"IP Address"`
	PublishedPorts string `json:"Published Ports"`
	Release        string `json:"Release"`
	Tags           string `json:"Tags"`
	Autostart      bool   `json:"-"`
	Template       string `json:"-"`
	Configured     bool   `json:"-"`
}

func (m *Manager) ListJails() ([]Jail, error) {
	out, err := m.output("list", "-j")
	if err != nil {
		if strings.Contains(out, "No jails found") {
			return []Jail{}, nil
		}
		return nil, err
	}
	// `bastille list -j` préfixe parfois "[ERROR]: No jails found." au JSON.
	lines := strings.Split(out, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "[" {
			start = i
			break
		}
	}
	if start < 0 {
		return []Jail{}, nil
	}
	var jails []Jail
	if err := json.Unmarshal([]byte(strings.Join(lines[start:], "\n")), &jails); err != nil {
		return nil, fmt.Errorf("lecture de la liste Bastille: %w", err)
	}
	byName := map[string]config.JailEntry{}
	for _, e := range m.Config.Jails.Entries {
		byName[e.Name] = e
	}
	for i := range jails {
		if e, ok := byName[jails[i].Name]; ok {
			jails[i].Autostart = e.Autostart
			jails[i].Template = e.Template
			jails[i].Configured = true
		}
	}
	sort.Slice(jails, func(i, j int) bool { return jails[i].Name < jails[j].Name })
	return jails, nil
}

func (m *Manager) Bootstrap(release string, pkgbase bool, out io.Writer) error {
	if release == "" {
		return fmt.Errorf("release requise")
	}
	if err := m.Sync(); err != nil {
		return err
	}
	args := []string{"bootstrap"}
	if pkgbase {
		args = append(args, "-p")
	}
	args = append(args, release)
	return m.stream(out, args...)
}

func (m *Manager) CreateJail(e config.JailEntry) error {
	release := e.Release
	if release == "" {
		release = m.Config.Jails.Release
	}
	if release == "" {
		return fmt.Errorf("release requise")
	}
	if e.IP == "" && !e.VNET {
		return fmt.Errorf("IP requise pour une jail standard")
	}
	noIP := e.VNET && e.IP == ""
	if err := m.Sync(); err != nil {
		return err
	}
	args := []string{"create"}
	if e.Type == "thick" {
		args = append(args, "-T")
	}
	if !e.Autostart {
		args = append(args, "--no-boot")
	}
	if e.VNET {
		args = append(args, "-V")
	}
	if noIP {
		args = append(args, "--no-ip")
	}
	if e.Priority > 0 {
		args = append(args, "-p", fmt.Sprintf("%d", e.Priority))
	}
	if len(e.Tags) > 0 {
		args = append(args, "--tags", strings.Join(e.Tags, ","))
	}
	if gw := m.Config.Jails.Network.Gateway; gw != "" {
		args = append(args, "-g", gw)
	}
	args = append(args, e.Name, release, e.IP)
	iface := e.Interface
	if iface == "" {
		iface = m.Config.Jails.Network.Interface
	}
	if e.VNET {
		if iface == "" {
			return fmt.Errorf("interface requise pour une jail VNET")
		}
		args = append(args, iface)
	} else if e.Interface != "" {
		args = append(args, e.Interface)
	}
	_, err := m.output(args...)
	return err
}

// ConsoleCommand prépare une session interactive dans une jail. La commande
// doit être lancée sous un PTY par l'appelant.
func (m *Manager) ConsoleCommand(name string) (*exec.Cmd, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("jail requise")
	}
	if !m.Configured() {
		return nil, fmt.Errorf("Bastille n'est pas configuré")
	}
	cmd := exec.Command(m.Bin, "console", name)
	env := m.env()
	env = append(env, "TERM=xterm-256color", "HOME=/root", "LANG=C.UTF-8")
	if os.Getenv("LD_LIBRARY_PATH") == "" {
		env = append(env, "LD_LIBRARY_PATH=/usr/local/lib/samba4")
	}
	cmd.Env = env
	return cmd, nil
}

func (m *Manager) ApplyTemplate(name, template string) (string, error) {
	if template == "" {
		return "", nil
	}
	if IsBuiltinTemplate(template) {
		if err := m.EnsureBuiltinTemplate(template); err != nil {
			return "", err
		}
	}
	return m.output("template", name, template)
}

func (m *Manager) Start(name string) (string, error)   { return m.output("start", name) }
func (m *Manager) Stop(name string) (string, error)    { return m.output("stop", name) }
func (m *Manager) Restart(name string) (string, error) { return m.output("restart", name) }

func (m *Manager) Destroy(name string) (string, error) {
	out, err := m.output("destroy", "-a", "-y", name)
	if err != nil {
		return out, err
	}
	// Bastille peut retourner 0 sans détruire une jail en cours : vérifier.
	jails, lerr := m.ListJails()
	if lerr == nil {
		for _, j := range jails {
			if strings.EqualFold(j.Name, name) {
				return out, fmt.Errorf("jail toujours présente après destroy: %s", name)
			}
		}
	}
	return out, nil
}
func (m *Manager) StartAll() (string, error) { return m.output("start", "--boot", "ALL") }
func (m *Manager) StopAll() (string, error)  { return m.output("stop", "ALL") }
func (m *Manager) DestroyRelease(name string) (string, error) {
	return m.output("destroy", "-y", name)
}

func (m *Manager) EnsureLoopback() error {
	n := m.Config.Jails.Network
	if n.EffectiveMode() != "loopback" {
		return nil
	}
	iface := n.EffectiveLoopback()
	if iface == "" {
		return nil
	}
	if err := exec.Command("ifconfig", iface).Run(); err == nil {
		return nil
	}
	// Crée lo1 puis le renomme en bastille0 si nécessaire.
	_ = exec.Command("ifconfig", "lo1", "create").Run()
	_ = exec.Command("ifconfig", "lo1", "name", iface).Run()
	out, err := exec.Command("ifconfig", iface, "up").CombinedOutput()
	if err != nil {
		return fmt.Errorf("création interface %s: %s: %w", iface, strings.TrimSpace(string(out)), err)
	}
	return nil
}

func (m *Manager) AddAlias(entry config.JailEntry) error {
	if entry.VNET || entry.IP == "" || entry.IP == "inherit" || entry.IP == "ip_hostname" {
		return nil
	}
	n := m.Config.Jails.Network
	iface := n.EffectiveLoopback()
	if n.EffectiveMode() == "shared" {
		iface = n.Shared
	}
	if iface == "" {
		return nil
	}
	cmd := exec.Command("ifconfig", iface, "inet", entry.IP+"/32", "alias")
	out, err := cmd.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "already exists") {
		return fmt.Errorf("alias %s sur %s: %s: %w", entry.IP, iface, strings.TrimSpace(string(out)), err)
	}
	return nil
}

func (m *Manager) RemoveAlias(entry config.JailEntry) {
	if entry.VNET || entry.IP == "" {
		return
	}
	n := m.Config.Jails.Network
	iface := n.EffectiveLoopback()
	if n.EffectiveMode() == "shared" {
		iface = n.Shared
	}
	if iface != "" {
		_ = exec.Command("ifconfig", iface, "inet", entry.IP, "-alias").Run()
	}
}

func (m *Manager) Version() string {
	cmd := exec.Command(m.Bin, "--version")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// OutputBuffer est un io.Writer thread-safe pour les jobs de bootstrap.
type OutputBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *OutputBuffer) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *OutputBuffer) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}
