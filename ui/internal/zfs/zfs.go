// Package zfs — primitives d'administration ZFS pour l'API.
// Les commandes sont best-effort : les erreurs sont renvoyées à l'appelant.
package zfs

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

type DetectedPool struct {
	Name   string `json:"name"`
	ID     string `json:"id"`
	State  string `json:"state"`
	Action string `json:"action"`
	Config string `json:"config"`
}

type Disk struct {
	Name           string `json:"name"`
	Mediasize      string `json:"mediasize"`
	MediasizeBytes int64  `json:"mediasize_bytes"`
	Sectorsize     int64  `json:"sectorsize"`
	Ident          string `json:"ident,omitempty"`
	Label          string `json:"label"`
}

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// parseImport extrait les pools de la sortie de `zpool import`.
func parseImport(out string) []DetectedPool {
	var pools []DetectedPool
	var cur *DetectedPool
	flush := func() {
		if cur != nil && cur.Name != "" {
			pools = append(pools, *cur)
		}
		cur = nil
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, " \t")
		if strings.HasPrefix(line, "pool: ") {
			flush()
			cur = &DetectedPool{Name: strings.TrimSpace(strings.TrimPrefix(line, "pool: "))}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(strings.TrimSpace(line), "id:"):
			cur.ID = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "id:"))
		case strings.HasPrefix(strings.TrimSpace(line), "state:"):
			cur.State = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "state:"))
		case strings.HasPrefix(strings.TrimSpace(line), "action:"):
			cur.Action = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "action:"))
		case strings.HasPrefix(strings.TrimSpace(line), "config:"):
			cur.Config = "présent"
		}
	}
	flush()
	return pools
}

// Detected liste les pools importables (zpool import) et déjà importés (zpool list).
func Detected() ([]DetectedPool, error) {
	out, _ := run("zpool", "import")
	pools := parseImport(out)
	if pools == nil {
		pools = []DetectedPool{}
	}
	current, _ := run("zpool", "list", "-H", "-o", "name,health")
	for _, line := range strings.Split(current, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			pools = append(pools, DetectedPool{Name: f[0], State: f[1], Action: "déjà importé"})
		}
	}
	return pools, nil
}

// Disks liste les disques vus par GEOM avec leur label GPT éventuel.
func Disks() ([]Disk, error) {
	out, err := run("geom", "disk", "list")
	if err != nil {
		return nil, err
	}
	var disks []Disk
	var cur *Disk
	flush := func() {
		if cur != nil && cur.Name != "" {
			disks = append(disks, *cur)
		}
		cur = nil
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Geom name: ") {
			flush()
			name := strings.TrimSpace(strings.TrimPrefix(line, "Geom name: "))
			// md(4) (root RAM), CD-ROM et lecteurs virtuels ne sont jamais des
			// disques de données : ne pas les proposer à la création d'un pool.
			if isVirtualDevice(name) {
				cur = nil
				continue
			}
			cur = &Disk{Name: name}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "mediasize: ") {
			// garder la taille lisible entre parenthèses si présente
			f := strings.Fields(line)
			if len(f) > 1 {
				cur.MediasizeBytes, _ = strconv.ParseInt(f[1], 10, 64)
			}
			re := regexp.MustCompile(`\(([^)]+)\)`)
			if m := re.FindStringSubmatch(line); len(m) == 2 {
				cur.Mediasize = m[1]
			} else if len(f) > 1 {
				cur.Mediasize = f[1]
			}
		}
		if strings.HasPrefix(strings.ToLower(line), "sectorsize:") {
			f := strings.Fields(line)
			if len(f) > 1 {
				cur.Sectorsize, _ = strconv.ParseInt(f[1], 10, 64)
			}
		}
		if strings.HasPrefix(strings.ToLower(line), "ident:") {
			cur.Ident = strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
		}
	}
	flush()
	for i := range disks {
		label, _ := run("gpart", "show", "-l", "/dev/"+disks[i].Name)
		for _, line := range strings.Split(label, "\n") {
			if l := partLabel(line); l != "" {
				disks[i].Label = l
				break
			}
		}
	}
	return disks, nil
}

func isVirtualDevice(name string) bool {
	for _, prefix := range []string{"md", "cd", "acd", "fd", "vnode", "zvol"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// partLabel lit le nom d'une ligne de `gpart show -l`. Le label est affiché
// sans le préfixe /dev/gpt/ et la 3e colonne est l'index de partition.
func partLabel(line string) string {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "=>") {
		return ""
	}
	f := strings.Fields(line)
	if len(f) < 4 {
		return ""
	}
	if _, err := strconv.Atoi(f[2]); err != nil {
		return ""
	}
	label := strings.TrimPrefix(f[3], "/dev/gpt/")
	if label == "" || label == "-" || label == "(null)" || strings.HasPrefix(label, "(") {
		return ""
	}
	if _, err := strconv.Atoi(label); err == nil {
		return ""
	}
	return label
}

var poolNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

var vdevTypes = map[string]int{
	"stripe": 1, "disk": 1,
	"mirror": 2, "raidz": 3, "raidz1": 3, "raidz2": 4, "raidz3": 5,
	"spare": 1, "cache": 1, "log": 1,
}

func ValidateCreate(name string, vdevs []config.Vdev) error {
	if !poolNameRE.MatchString(name) {
		return fmt.Errorf("nom de pool invalide: %q", name)
	}
	if len(vdevs) == 0 {
		return fmt.Errorf("au moins un vdev est requis")
	}
	for _, v := range vdevs {
		min, ok := vdevTypes[strings.ToLower(v.Type)]
		if !ok {
			return fmt.Errorf("type de vdev inconnu: %q", v.Type)
		}
		if len(v.Disks) < min {
			return fmt.Errorf("%s nécessite au moins %d disque(s)", v.Type, min)
		}
		for _, d := range v.Disks {
			if !poolNameRE.MatchString(d) {
				return fmt.Errorf("nom de disque invalide: %q", d)
			}
		}
	}
	return nil
}

// Create crée un pool après classification et revalidation des disques.
// L'API impose en plus un jeton de confirmation ; ce wrapper reste sûr pour
// les appelants internes.
func Create(name, mountpoint string, vdevs []config.Vdev) ([]string, error) {
	plan, err := PlanPoolCreate(name, mountpoint, vdevs)
	if err != nil {
		return nil, err
	}
	if _, err := ExecutePlan(plan); err != nil {
		return nil, err
	}
	return plan.Labels, nil
}

// Import importe un pool existant sans toucher à zpool.cache.
func Import(name, newName string, force bool) ([]DatasetInfo, error) {
	if !poolNameRE.MatchString(name) {
		return nil, fmt.Errorf("nom de pool invalide: %q", name)
	}
	args := []string{"import", "-o", "cachefile=none"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, name)
	if newName != "" {
		if !poolNameRE.MatchString(newName) {
			return nil, fmt.Errorf("nouveau nom invalide: %q", newName)
		}
		args = append(args, newName)
		name = newName
	}
	if out, err := run("zpool", args...); err != nil {
		return nil, fmt.Errorf("zpool import: %s: %w", out, err)
	}
	return Datasets(name)
}

// Datasets liste les datasets existants d'un pool avec leur mountpoint.
func Datasets(pool string) ([]DatasetInfo, error) {
	out, err := run("zfs", "list", "-r", "-H", "-o", "name,mountpoint", pool)
	if err != nil {
		return nil, err
	}
	var res []DatasetInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			res = append(res, DatasetInfo{Name: f[0], Mountpoint: f[1], Deletable: true})
		}
	}
	return res, nil
}

// Status renvoie la sortie de zpool status.
func Status(name string) (string, error) {
	return run("zpool", "status", name)
}
