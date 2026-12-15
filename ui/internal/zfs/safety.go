package zfs

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

type DiskState string

const (
	StateEmpty             DiskState = "EMPTY"
	StateEmptyZFSPartition DiskState = "EMPTY_ZFS_PARTITION"
	StateImportablePool    DiskState = "IMPORTABLE_POOL"
	StateZFSMember         DiskState = "ZFS_MEMBER"
	StateForeignFS         DiskState = "FOREIGN_FS"
	StateBoot              DiskState = "BOOT"
	StateUnknown           DiskState = "UNKNOWN"
)

type PartitionInfo struct {
	Provider string `json:"provider"`
	Type     string `json:"type"`
	Label    string `json:"label,omitempty"`
	Size     int64  `json:"size_bytes,omitempty"`
}

type ClassifiedDisk struct {
	Disk
	State       DiskState       `json:"state"`
	Reason      string          `json:"reason"`
	Fingerprint string          `json:"fingerprint"`
	HasGPT      bool            `json:"has_gpt"`
	Partitions  []PartitionInfo `json:"partitions,omitempty"`
}

// fingerprint lie le jeton à l'identité du disque, à sa table et aux pools
// actifs/importables qui le référencent. Tout changement invalide l'aperçu.
func fingerprint(d Disk, gpart, labels, poolEvidence string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\n%s\n%s\n%d\n%s\n%s\n%s", d.Name, d.Ident, d.Mediasize, d.Sectorsize, gpart, labels, poolEvidence)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func exactDeviceRef(out, name string) bool {
	for _, line := range strings.Split(out, "\n") {
		for _, field := range strings.Fields(line) {
			field = strings.Trim(field, "(),")
			if field == name || field == "/dev/"+name || field == "gpt/"+name || field == "/dev/gpt/"+name {
				return true
			}
		}
	}
	return false
}

func diskPoolEvidence(d Disk, importOut, statusOut string) string {
	var lines []string
	for _, out := range []string{importOut, statusOut} {
		for _, line := range strings.Split(out, "\n") {
			if exactDeviceRef(line, d.Name) || (d.Label != "" && exactDeviceRef(line, d.Label)) {
				lines = append(lines, strings.TrimSpace(line))
			}
		}
	}
	return strings.Join(lines, "\n")
}

// Classify détermine si un disque peut rejoindre un pool sans effacer de données.
// En cas de doute, l'état est UNKNOWN et aucune écriture n'est autorisée.
func Classify(d Disk) ClassifiedDisk {
	importOut, importErr := run("zpool", "import")
	statusOut, statusErr := run("zpool", "status", "-P")
	return classify(d, importOut, importErr, statusOut, statusErr)
}

// classifyProbe isole les commandes système pour rendre la classification
// testable sans toucher à de vrais disques.
type classifyProbe struct {
	partitions func(dev string) (string, error)
	labels     func(dev string) (string, error)
	signature  func(dev string) (string, error)
	zero       func(dev string, size int64) bool
}

var systemProbe = classifyProbe{
	partitions: func(dev string) (string, error) { return run("gpart", "show", "-p", dev) },
	labels:     func(dev string) (string, error) { return run("gpart", "show", "-l", dev) },
	signature:  func(dev string) (string, error) { return run("file", "-s", dev) },
	zero:       zeroSample,
}

func classify(d Disk, importOut string, importErr error, statusOut string, statusErr error) ClassifiedDisk {
	return classifyWith(d, importOut, importErr, statusOut, statusErr, systemProbe)
}

func classifyWith(d Disk, importOut string, importErr error, statusOut string, statusErr error, probe classifyProbe) ClassifiedDisk {
	dev := "/dev/" + d.Name
	gpartOut, gpartErr := probe.partitions(dev)
	labelOut, _ := probe.labels(dev)
	evidence := diskPoolEvidence(d, importOut, statusOut)
	res := ClassifiedDisk{
		Disk:        d,
		State:       StateUnknown,
		Fingerprint: fingerprint(d, gpartOut, labelOut, evidence),
		HasGPT:      gpartErr == nil && gpartOut != "",
	}

	// Une erreur des commandes ZFS ne permet pas de prouver que le disque est
	// libre. On refuse sauf si la sortie explicite dit qu'aucun pool n'existe.
	if (importErr != nil && !strings.Contains(strings.ToLower(importOut), "no pools available")) ||
		(statusErr != nil && !strings.Contains(strings.ToLower(statusOut), "no pools available")) {
		res.Reason = "état ZFS indisponible ; classification conservatrice"
		return res
	}

	var partitions []PartitionInfo
	if gpartErr == nil && gpartOut != "" &&
		!strings.Contains(strings.ToLower(gpartOut), "no such geom") &&
		!strings.Contains(strings.ToLower(gpartOut), "not present") {
		partitions = parsePartitions(gpartOut, labelOut)
	}
	if d.Sectorsize > 0 {
		for i := range partitions {
			partitions[i].Size *= d.Sectorsize
		}
	}
	res.Partitions = partitions
	for _, p := range partitions {
		if p.Label == "nasos" || p.Label == "nasos_a" || p.Label == "nasos_b" || p.Label == "nascfg" || strings.Contains(p.Type, "efi") || strings.Contains(p.Type, "boot") {
			res.State = StateBoot
			res.Reason = "partition de boot/configuration du système"
			return res
		}
	}

	if exactDeviceRef(statusOut, d.Name) || (d.Label != "" && exactDeviceRef(statusOut, d.Label)) {
		res.State = StateZFSMember
		res.Reason = "disque déjà membre d'un pool importé"
		return res
	}
	if exactDeviceRef(importOut, d.Name) || (d.Label != "" && exactDeviceRef(importOut, d.Label)) {
		res.State = StateImportablePool
		res.Reason = "pool ZFS exporté détecté ; l'import est proposé avant tout formatage"
		return res
	}

	if gpartErr != nil || gpartOut == "" || strings.Contains(strings.ToLower(gpartOut), "not present") {
		out, err := probe.signature(dev)
		lower := strings.ToLower(out)
		if err != nil || out == "" {
			res.Reason = "aucune table GPT et signature illisible"
			return res
		}
		switch {
		case strings.Contains(lower, "zfs"):
			res.State = StateImportablePool
			res.Reason = "signature ZFS résiduelle détectée"
		case strings.Contains(lower, "efi"), strings.Contains(lower, "dos boot"), strings.Contains(lower, "boot sector"):
			res.State = StateBoot
			res.Reason = "signature de boot détectée"
		case strings.Contains(lower, "ufs"), strings.Contains(lower, "fat"), strings.Contains(lower, "ntfs"),
			strings.Contains(lower, "exfat"), strings.Contains(lower, "iso"), strings.Contains(lower, "geli"):
			res.State = StateForeignFS
			res.Reason = "système de fichiers étranger détecté"
		case strings.Contains(lower, "data"), strings.Contains(lower, "empty"):
			if probe.zero(dev, d.MediasizeBytes) {
				res.State = StateEmpty
				res.Reason = "aucune table ni signature ; début et fin du disque à zéro"
			} else {
				res.State = StateForeignFS
				res.Reason = "données présentes sans table reconnue ; effacement explicite requis"
			}
		default:
			res.Reason = "signature non reconnue"
		}
		return res
	}

	if len(partitions) == 0 {
		res.State = StateEmpty
		res.Reason = "table GPT vide"
		return res
	}

	var zfsParts []PartitionInfo
	hasOther := false
	for _, p := range partitions {
		if strings.Contains(p.Type, "freebsd-zfs") {
			zfsParts = append(zfsParts, p)
		} else {
			hasOther = true
		}
	}
	if hasOther || len(zfsParts) != 1 {
		res.State = StateForeignFS
		res.Reason = "partitions non-ZFS ou plusieurs partitions ZFS détectées"
		return res
	}

	p := zfsParts[0]
	out, err := probe.signature("/dev/" + p.Provider)
	lower := strings.ToLower(out)
	if strings.Contains(lower, "zfs") {
		res.State = StateImportablePool
		res.Reason = "signature ZFS détectée dans la partition"
		return res
	}
	if err != nil || out == "" {
		res.Reason = "contenu de la partition ZFS illisible"
		return res
	}
	if probe.zero("/dev/"+p.Provider, p.Size) {
		res.State = StateEmptyZFSPartition
		res.Reason = "partition GPT freebsd-zfs sans pool ni données détectées"
		return res
	}
	res.State = StateForeignFS
	res.Reason = "la partition ZFS contient des données non reconnues"
	return res
}

// zeroSample vérifie le début et la fin d'un périphérique. Ce n'est pas une
// preuve cryptographique d'un disque vide : la confirmation opérateur et la
// revalidation restent obligatoires.
func zeroSample(path string, size int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if size <= 0 {
		return false
	}
	sample := int64(1 << 20)
	half := size / 2
	if half < sample {
		sample = half
	}
	if sample <= 0 {
		return false
	}
	buf := make([]byte, sample)
	if _, err := f.ReadAt(buf, 0); err != nil && err != io.EOF {
		return false
	}
	for _, b := range buf {
		if b != 0 {
			return false
		}
	}
	if _, err := f.ReadAt(buf, size-int64(sample)); err != nil && err != io.EOF {
		return false
	}
	for _, b := range buf {
		if b != 0 {
			return false
		}
	}
	return true
}

func parsePartitions(gpart, labels string) []PartitionInfo {
	// gpart show -l et gpart show -p listent les partitions dans le même ordre.
	// On associe donc les labels par position, sans supposer le format du provider.
	var orderedLabels []string
	for _, line := range strings.Split(labels, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 4 || strings.HasPrefix(strings.TrimSpace(line), "=>") {
			continue
		}
		if _, err := strconv.Atoi(fields[2]); err != nil {
			continue
		}
		_, label := parseLabelLine(line)
		orderedLabels = append(orderedLabels, label)
	}
	var res []PartitionInfo
	for _, line := range strings.Split(gpart, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "=>") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		// `gpart show` ajoute une pseudo-ligne pour l'espace libre : ce n'est
		// pas une partition et elle ne doit pas rendre le disque "occupé".
		if f[2] == "-" || f[3] == "free" {
			continue
		}
		label := ""
		if len(res) < len(orderedLabels) {
			label = orderedLabels[len(res)]
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		res = append(res, PartitionInfo{Provider: f[2], Type: f[3], Label: label, Size: size})
	}
	return res
}

func parseLabelLine(line string) (index, label string) {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "=>") {
		return "", ""
	}
	f := strings.Fields(line)
	if len(f) < 4 {
		return "", ""
	}
	if _, err := strconv.Atoi(f[2]); err != nil {
		return "", ""
	}
	label = strings.TrimPrefix(f[3], "/dev/gpt/")
	if label == "" || label == "-" || label == "(null)" || strings.HasPrefix(label, "(") {
		return "", ""
	}
	if _, err := strconv.Atoi(label); err == nil {
		return "", ""
	}
	return f[2], label
}

// ClassifyAll classifie tous les disques visibles avec une seule lecture ZFS.
func ClassifyAll() ([]ClassifiedDisk, error) {
	disks, err := Disks()
	if err != nil {
		return nil, err
	}
	importOut, importErr := run("zpool", "import")
	statusOut, statusErr := run("zpool", "status", "-P")
	res := make([]ClassifiedDisk, 0, len(disks))
	for _, d := range disks {
		res = append(res, classify(d, importOut, importErr, statusOut, statusErr))
	}
	return res, nil
}

// ClassifyDisk résout un nom de disque, un provider ou un label GPT.
func ClassifyDisk(name string) (ClassifiedDisk, error) {
	all, err := ClassifyAll()
	if err != nil {
		return ClassifiedDisk{}, err
	}
	return findClassified(all, name)
}

func findClassified(all []ClassifiedDisk, name string) (ClassifiedDisk, error) {
	name = strings.TrimSpace(name)
	var found *ClassifiedDisk
	for i := range all {
		d := &all[i]
		if d.Name == name || (d.Label != "" && d.Label == name) {
			if found != nil {
				return ClassifiedDisk{}, fmt.Errorf("label ambigu: %s", name)
			}
			found = d
			continue
		}
		if strings.HasPrefix(name, d.Name+"p") {
			if _, err := strconv.Atoi(strings.TrimPrefix(name, d.Name+"p")); err == nil && found == nil {
				found = d
			}
		}
	}
	if found == nil {
		return ClassifiedDisk{}, fmt.Errorf("disque inconnu: %s", name)
	}
	return *found, nil
}

// ValidateForCreate vérifie que chaque disque est vide et que son empreinte
// n'a pas changé depuis l'aperçu.
func ValidateForCreate(vdevs []config.Vdev, expected map[string]string) error {
	all, err := ClassifyAll()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, v := range vdevs {
		for _, name := range v.Disks {
			d, err := findClassified(all, name)
			if err != nil {
				return err
			}
			if seen[d.Name] {
				return fmt.Errorf("disque utilisé plusieurs fois: %s", d.Name)
			}
			seen[d.Name] = true
			if d.State != StateEmpty && d.State != StateEmptyZFSPartition {
				return fmt.Errorf("disque %s non ajoutable: %s (%s)", name, d.State, d.Reason)
			}
			if want := expected[name]; want != "" && want != d.Fingerprint {
				return fmt.Errorf("empreinte du disque %s a changé depuis l'aperçu", name)
			}
		}
	}
	return nil
}

// PlanJSON fournit une représentation stable pour les empreintes d'opération.
func PlanJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
