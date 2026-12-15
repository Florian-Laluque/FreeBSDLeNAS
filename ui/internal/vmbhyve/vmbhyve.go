// Package vmbhyve pilote vm-bhyve. Toute la configuration et les disques
// vivent sous le dataset du pool de données ; le root RAM ne contient que les
// binaires et les fichiers générés dans /etc.
package vmbhyve

import (
	"crypto/sha1"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

type Manager struct {
	Config  *config.Config
	Dataset string
	VMDir   string
	Bin     string
	// mountCheck permet aux tests de simuler un dataset monté.
	mountCheck func() bool
}

func New(c *config.Config) (*Manager, error) {
	if c.VMs.Dataset == "" {
		return nil, fmt.Errorf("aucun dataset vm-bhyve configuré (vms.dataset)")
	}
	mp, ok := datasetMountpoint(c, c.VMs.Dataset)
	if !ok {
		return nil, fmt.Errorf("dataset vm-bhyve non déclaré dans storage.pools: %s", c.VMs.Dataset)
	}
	bin := "vm"
	if _, err := os.Stat("/usr/local/sbin/vm"); err == nil {
		bin = "/usr/local/sbin/vm"
	}
	return &Manager{Config: c, Dataset: c.VMs.Dataset, VMDir: mp, Bin: bin}, nil
}

func datasetMountpoint(c *config.Config, name string) (string, bool) {
	for _, p := range c.Storage.Pools {
		for _, d := range p.Datasets {
			if d.Name == name {
				if d.Mountpoint != "" {
					return d.Mountpoint, true
				}
				return "/mnt/" + d.Name, true
			}
		}
	}
	if c.Storage.Pool != "" && strings.HasPrefix(name, c.Storage.Pool+"/") {
		return "/mnt/" + name, true
	}
	return "", false
}

// Mounted indique si le dataset vm-bhyve est monté.
func (m *Manager) mounted() bool {
	if m.mountCheck != nil {
		return m.mountCheck()
	}
	return m.Mounted()
}

func (m *Manager) Mounted() bool {
	out, err := exec.Command("zfs", "get", "-H", "-o", "value", "mounted", m.Dataset).Output()
	return err == nil && strings.TrimSpace(string(out)) == "yes"
}

func (m *Manager) Installed() bool {
	_, err := exec.LookPath(m.Bin)
	return err == nil
}

// Available indique si bhyve peut tourner (module vmm chargé, VT-x présent).
func (m *Manager) Available() (bool, string) {
	if !m.Installed() {
		return false, "vm-bhyve n'est pas installé dans l'image"
	}
	if _, err := exec.LookPath("bhyve"); err != nil {
		if _, statErr := os.Stat("/usr/sbin/bhyve"); statErr != nil {
			return false, "bhyve indisponible : binaire bhyve absent (FreeBSD-bhyve)"
		}
	}
	if _, err := os.Stat("/dev/vmmctl"); err != nil {
		return false, "bhyve indisponible : /dev/vmmctl absent (module vmm non chargé)"
	}
	return true, ""
}

func (m *Manager) env() []string {
	return append(os.Environ(),
		"VM_DIR="+m.VMDir,
		"vm_dir=zfs:"+m.Dataset,
	)
}

func (m *Manager) run(args ...string) (string, error) {
	cmd := exec.Command(m.Bin, args...)
	cmd.Env = m.env()
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("vm %s: %s: %w", strings.Join(args, " "), text, err)
	}
	return text, nil
}

// Sync rend l'état du dataset conforme à config.VMs : dossiers vm-bhyve,
// fichiers <name>/<name>.conf et disques sparse. Ne supprime jamais de données.
func (m *Manager) Sync() error {
	if err := m.ensureDir(); err != nil {
		return err
	}
	for _, e := range m.Config.VMs.Entries {
		if err := m.syncGuest(e); err != nil {
			return fmt.Errorf("vm %s: %w", e.Name, err)
		}
	}
	// Le switch est créé au mieux : il dépend de l'interface physique.
	if m.Config.VMs.Interface != "" && m.Installed() {
		sw := m.Config.VMs.EffectiveSwitch()
		if _, err := m.run("switch", "create", sw); err == nil {
			_, _ = m.run("switch", "add", sw, m.Config.VMs.Interface)
		}
	}
	return nil
}

func (m *Manager) ensureDir() error {
	// Ne jamais écrire dans le root RAM si le dataset n'est pas monté (au
	// boot, apply-config passe avant nas_zfs : vms-sync est appelé après).
	if !m.mounted() {
		_ = exec.Command("zfs", "mount", m.Dataset).Run()
	}
	if !m.mounted() {
		return fmt.Errorf("dataset %s non monté", m.Dataset)
	}
	for _, d := range []string{"", ".config", ".templates", ".iso", ".img"} {
		dir := filepath.Join(m.VMDir, d)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("création %s: %w", dir, err)
		}
	}
	sysconf := filepath.Join(m.VMDir, ".config", "system.conf")
	if _, err := os.Stat(sysconf); os.IsNotExist(err) {
		_ = os.WriteFile(sysconf, []byte("# Généré par nasctl — vm-bhyve\nconsole=\"nmdm\"\n"), 0o644)
	}
	return nil
}

func (m *Manager) syncGuest(e config.VMEntry) error {
	dir := filepath.Join(m.VMDir, e.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	conf := filepath.Join(dir, e.Name+".conf")
	if err := os.WriteFile(conf, []byte(RenderGuestConfig(e, m.Config.VMs.EffectiveSwitch(), m.Dataset)), 0o644); err != nil {
		return fmt.Errorf("écriture %s: %w", conf, err)
	}
	disk := filepath.Join(dir, "disk0.img")
	if _, err := os.Stat(disk); os.IsNotExist(err) {
		size, err := ParseSize(e.Disk)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(disk, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := f.Truncate(size); err != nil {
			return fmt.Errorf("création disque %s: %w", disk, err)
		}
	}
	return nil
}

// RenderGuestConfig produit le fichier <name>.conf de vm-bhyve.
func RenderGuestConfig(e config.VMEntry, networkSwitch, dataset string) string {
	loader := e.Loader
	if loader == "" {
		loader = "uefi"
	}
	cpus := e.CPUs
	if cpus <= 0 {
		cpus = 2
	}
	memory := e.Memory
	if memory == "" {
		memory = "2G"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Généré par nasctl — VM %s\n", e.Name)
	fmt.Fprintf(&b, "loader=%q\n", loader)
	fmt.Fprintf(&b, "cpu=%d\n", cpus)
	fmt.Fprintf(&b, "memory=%q\n", memory)
	fmt.Fprintf(&b, "uuid=%q\n", DeterministicUUID(dataset+"/"+e.Name))
	b.WriteString("network0_type=\"virtio-net\"\n")
	fmt.Fprintf(&b, "network0_switch=%q\n", networkSwitch)
	b.WriteString("disk0_type=\"virtio-blk\"\n")
	b.WriteString("disk0_dev=\"file\"\n")
	b.WriteString("disk0_name=\"disk0.img\"\n")
	return b.String()
}

// DeterministicUUID dérive un UUID stable du dataset et du nom : réécrire la
// configuration ne change pas l'identité de la VM vue par vm-bhyve.
func DeterministicUUID(seed string) string {
	sum := sha1.Sum([]byte(seed))
	b := sum[:16]
	b[6] = (b[6] & 0x0f) | 0x50 // version 5
	b[8] = (b[8] & 0x3f) | 0x80 // variant RFC 4122
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ParseSize convertit "20G" / "512M" en octets.
func ParseSize(size string) (int64, error) {
	s := strings.TrimSpace(strings.ToUpper(size))
	if s == "" {
		return 0, fmt.Errorf("taille vide")
	}
	mult := int64(1 << 30)
	switch s[len(s)-1] {
	case 'M':
		mult = 1 << 20
	case 'G':
		mult = 1 << 30
	default:
		return 0, fmt.Errorf("taille invalide %q (ex. 20G)", size)
	}
	n, err := strconv.ParseInt(s[:len(s)-1], 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("taille invalide %q", size)
	}
	return n * mult, nil
}

func (m *Manager) List() (string, error) { return m.run("list") }

func (m *Manager) Start(name string) (string, error)   { return m.run("start", name) }
func (m *Manager) Stop(name string) (string, error)    { return m.run("stop", name) }
func (m *Manager) Restart(name string) (string, error) { return m.run("restart", name) }

// Destroy supprime la VM (arrêt puis suppression des fichiers). L'appelant
// doit avoir validé la confirmation.
func (m *Manager) Destroy(name string) (string, error) {
	out, err := m.run("destroy", "-f", name)
	if err != nil {
		return out, err
	}
	return out, os.RemoveAll(filepath.Join(m.VMDir, name))
}
