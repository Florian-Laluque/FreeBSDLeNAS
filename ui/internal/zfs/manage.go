package zfs

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type PoolInfo struct {
	Name        string         `json:"name"`
	Size        string         `json:"size"`
	Allocated   string         `json:"allocated"`
	Free        string         `json:"free"`
	Capacity    string         `json:"capacity"`
	CapacityPct int            `json:"capacity_pct"`
	Health      string         `json:"health"`
	Altroot     string         `json:"altroot"`
	Mountpoint  string         `json:"mountpoint"`
	Status      string         `json:"status"`
	History     string         `json:"history,omitempty"`
	Datasets    []DatasetInfo  `json:"datasets"`
	Volumes     []VolumeInfo   `json:"volumes"`
	Snapshots   []SnapshotInfo `json:"snapshots"`
}

type DiskInfo struct {
	ClassifiedDisk
	UsedBy string `json:"used_by"`
	Temp   string `json:"temperature"`
	Health string `json:"health"`
}

type DatasetInfo struct {
	Name         string `json:"name"`
	Mountpoint   string `json:"mountpoint"`
	Compression  string `json:"compression"`
	Quota        string `json:"quota"`
	Readonly     string `json:"readonly"`
	Available    string `json:"available"`
	Used         string `json:"used"`
	Deletable    bool   `json:"deletable"`
	DeleteReason string `json:"delete_reason,omitempty"`
}

type VolumeInfo struct {
	Name      string `json:"name"`
	Size      string `json:"size"`
	Used      string `json:"used"`
	Available string `json:"available"`
	Blocksize string `json:"blocksize"`
}

type SnapshotInfo struct {
	Name       string `json:"name"`
	Used       string `json:"used"`
	Referenced string `json:"referenced"`
	Creation   string `json:"creation"`
}

var tempRE = regexp.MustCompile(`(?i)(?:Temperature_Celsius|Temperature:)[^0-9]*([0-9]+)`)

func smartInfo(disk string) (temp, health string) {
	out, err := run(smartctlPath(), "-H", "-A", "/dev/"+disk)
	if err != nil && out == "" {
		return "—", "—"
	}
	if m := tempRE.FindStringSubmatch(out); len(m) == 2 {
		temp = m[1] + " °C"
	} else {
		temp = "—"
	}
	if strings.Contains(strings.ToUpper(out), "PASSED") {
		health = "OK"
	} else if strings.Contains(strings.ToUpper(out), "FAILED") {
		health = "FAILED"
	} else {
		health = "—"
	}
	return temp, health
}

// DisksInfo enrichit Disks avec la température, la santé SMART et le pool utilisateur.
func DisksInfo() ([]DiskInfo, error) {
	disks, err := ClassifyAll()
	if err != nil {
		return nil, err
	}
	out, _ := run("zpool", "status", "-P")
	owners := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, "gpt/"); i >= 0 {
			label := strings.Fields(line[i+4:])
			if len(label) > 0 {
				owners[label[0]] = "utilisé"
			}
		}
	}
	res := make([]DiskInfo, 0, len(disks))
	for _, d := range disks {
		temp, health := smartInfo(d.Name)
		res = append(res, DiskInfo{ClassifiedDisk: d, UsedBy: owners[d.Label], Temp: temp, Health: health})
	}
	return res, nil
}

// PoolsInfo renvoie la liste complète des pools importés et de leurs datasets.
func PoolsInfo() ([]PoolInfo, error) {
	out, err := run("zpool", "list", "-H", "-o", "name,size,allocated,free,capacity,health,altroot")
	if err != nil {
		return []PoolInfo{}, nil
	}
	var res []PoolInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 7 {
			continue
		}
		p := PoolInfo{Name: f[0], Size: f[1], Allocated: f[2], Free: f[3], Capacity: f[4], Health: f[5], Altroot: f[6]}
		p.CapacityPct, _ = strconv.Atoi(strings.TrimSuffix(p.Capacity, "%"))
		p.Mountpoint, _ = run("zfs", "get", "-H", "-o", "value", "mountpoint", p.Name)
		p.Status, _ = Status(p.Name)
		p.History = limitedHistory(p.Name, 80)
		p.Datasets, _ = DatasetList(p.Name)
		p.Volumes, _ = VolumeList(p.Name)
		p.Snapshots, _ = SnapshotList(p.Name)
		markDeletable(&p)
		res = append(res, p)
	}
	if res == nil {
		res = []PoolInfo{}
	}
	return res, nil
}

func DatasetList(pool string) ([]DatasetInfo, error) {
	out, err := run("zfs", "list", "-r", "-H", "-o", "name,mountpoint,compression,quota,readonly,available,used", pool)
	if err != nil {
		return nil, err
	}
	var res []DatasetInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 7 {
			res = append(res, DatasetInfo{
				Name: f[0], Mountpoint: f[1], Compression: f[2], Quota: f[3],
				Readonly: f[4], Available: f[5], Used: f[6],
			})
		}
	}
	return res, nil
}

// markDeletable explique pourquoi un dataset ne peut pas être supprimé en un
// clic : racine du pool, enfants ou snapshots. L'API de suppression applique la
// même règle côté serveur.
func markDeletable(p *PoolInfo) {
	for i := range p.Datasets {
		d := &p.Datasets[i]
		d.Deletable = true
		switch {
		case d.Name == p.Name:
			d.Deletable = false
			d.DeleteReason = "dataset racine du pool"
		case hasSnapshot(p.Snapshots, d.Name):
			d.Deletable = false
			d.DeleteReason = "contient des snapshots"
		case hasChildDataset(p.Datasets, d.Name):
			d.Deletable = false
			d.DeleteReason = "contient des sous-datasets"
		}
	}
}

func hasSnapshot(snaps []SnapshotInfo, dataset string) bool {
	for _, s := range snaps {
		if strings.HasPrefix(s.Name, dataset+"@") {
			return true
		}
	}
	return false
}

func hasChildDataset(datasets []DatasetInfo, name string) bool {
	for _, d := range datasets {
		if strings.HasPrefix(d.Name, name+"/") {
			return true
		}
	}
	return false
}

func limitedHistory(pool string, max int) string {
	out, _ := run("zpool", "history", pool)
	lines := strings.Split(out, "\n")
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return strings.Join(lines, "\n")
}

func VolumeList(pool string) ([]VolumeInfo, error) {
	out, err := run("zfs", "list", "-r", "-t", "volume", "-H", "-o", "name,volsize,used,available,volblocksize", pool)
	if err != nil {
		return nil, err
	}
	var res []VolumeInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 5 {
			res = append(res, VolumeInfo{Name: f[0], Size: f[1], Used: f[2], Available: f[3], Blocksize: f[4]})
		}
	}
	return res, nil
}

func SnapshotList(pool string) ([]SnapshotInfo, error) {
	out, err := run("zfs", "list", "-r", "-t", "snapshot", "-H", "-o", "name,used,refer,creation", pool)
	if err != nil {
		return nil, err
	}
	var res []SnapshotInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 4 {
			res = append(res, SnapshotInfo{Name: f[0], Used: f[1], Referenced: f[2], Creation: strings.Join(f[3:], " ")})
		}
	}
	return res, nil
}

// Tool exécute une action de pool après construction et revalidation du plan.
func Tool(name, action, device, newDevice string, confirm bool) (string, error) {
	action = strings.ToLower(action)
	destructive := map[string]bool{
		"replace": true, "attach": true, "detach": true, "add": true, "remove": true,
		"export": true, "offline": true,
	}
	if destructive[action] && !confirm {
		return "", fmt.Errorf("action destructive: confirmation requise")
	}
	plan, err := PlanPoolTool(name, action, device, newDevice)
	if err != nil {
		return "", err
	}
	return ExecutePlan(plan)
}

func CreateDataset(name, mountpoint, compression, quota string, readonly bool) error {
	if name == "" {
		return fmt.Errorf("nom de dataset requis")
	}
	if compression == "" {
		compression = "lz4"
	}
	args := []string{"create", "-o", "mountpoint=" + mountpoint, "-o", "compression=" + compression}
	if quota != "" {
		args = append(args, "-o", "quota="+quota)
	}
	if readonly {
		args = append(args, "-o", "readonly=on")
	}
	args = append(args, name)
	out, err := run("zfs", args...)
	return zfsError("zfs create", out, err)
}

func DeleteDataset(name string, confirm bool) error {
	if !confirm {
		return fmt.Errorf("confirmation requise")
	}
	out, err := run("zfs", "destroy", name)
	return zfsError("zfs destroy", out, err)
}

func SetDataset(name, property, value string) error {
	if property == "" {
		return fmt.Errorf("propriété requise")
	}
	out, err := run("zfs", "set", property+"="+value, name)
	return zfsError("zfs set", out, err)
}

func CreateSnapshot(path, name string, recursive bool) error {
	if path == "" || name == "" {
		return fmt.Errorf("path et name requis")
	}
	args := []string{"snapshot"}
	if recursive {
		args = append(args, "-r")
	}
	args = append(args, path+"@"+name)
	out, err := run("zfs", args...)
	return zfsError("zfs snapshot", out, err)
}

func DeleteSnapshot(name string, confirm bool) error {
	if !confirm {
		return fmt.Errorf("confirmation requise")
	}
	out, err := run("zfs", "destroy", name)
	return zfsError("zfs destroy", out, err)
}

func RollbackSnapshot(name string, confirm bool) error {
	if !confirm {
		return fmt.Errorf("confirmation requise")
	}
	out, err := run("zfs", "rollback", name)
	return zfsError("zfs rollback", out, err)
}

func CloneSnapshot(snapshot, target string) error {
	if snapshot == "" || target == "" {
		return fmt.Errorf("snapshot et target requis")
	}
	out, err := run("zfs", "clone", snapshot, target)
	return zfsError("zfs clone", out, err)
}

func CreateVolume(name, size, blocksize string) error {
	if name == "" || size == "" {
		return fmt.Errorf("nom et taille requis")
	}
	args := []string{"create", "-V", size}
	if blocksize != "" {
		args = append(args, "-o", "volblocksize="+blocksize)
	}
	args = append(args, name)
	out, err := run("zfs", args...)
	return zfsError("zfs create -V", out, err)
}

func DeleteVolume(name string, confirm bool) error {
	if !confirm {
		return fmt.Errorf("confirmation requise")
	}
	out, err := run("zfs", "destroy", name)
	return zfsError("zfs destroy", out, err)
}

func zfsError(action, out string, err error) error {
	if err == nil {
		return nil
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return fmt.Errorf("%s: %w", action, err)
	}
	return fmt.Errorf("%s: %s: %w", action, out, err)
}

// VolumeExists vérifie qu'un zvol existe réellement avant de l'exposer en iSCSI.
func VolumeExists(name string) bool {
	_, err := run("zfs", "list", "-H", "-o", "name", "-t", "volume", name)
	return err == nil
}
