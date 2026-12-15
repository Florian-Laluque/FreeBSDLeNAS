package nasctl

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// gptPartition décrit une partition trouvée dans `gpart list`.
type gptPartition struct {
	Disk   string
	Name   string
	Label  string
	Index  int
	Bootme bool
}

var gpartNameRE = regexp.MustCompile(`^\d+\. Name: (\S+)`)

// parseGpartList lit la sortie de `gpart list` (format stable FreeBSD) et
// renvoie les partitions des providers (pas les consumers).
func parseGpartList(out string) []gptPartition {
	var parts []gptPartition
	disk := ""
	inProviders := false
	var cur *gptPartition
	flush := func() {
		if cur != nil {
			parts = append(parts, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(out, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "Geom name: "):
			flush()
			disk = strings.TrimSpace(strings.TrimPrefix(trim, "Geom name: "))
			inProviders = false
		case trim == "Providers:":
			inProviders = true
		case trim == "Consumers:":
			flush()
			inProviders = false
		case inProviders && gpartNameRE.MatchString(line):
			flush()
			m := gpartNameRE.FindStringSubmatch(line)
			cur = &gptPartition{Disk: disk, Name: m[1]}
		case cur != nil && strings.HasPrefix(trim, "index: "):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trim, "index: "))); err == nil {
				cur.Index = n
			}
		case cur != nil && strings.HasPrefix(trim, "label: "):
			cur.Label = strings.TrimSpace(strings.TrimPrefix(trim, "label: "))
		case cur != nil && strings.HasPrefix(trim, "attrib:"):
			if strings.Contains(strings.ToLower(trim), "bootme") {
				cur.Bootme = true
			}
		}
	}
	flush()
	return parts
}

type SlotState struct {
	Slot    string `json:"slot"`
	Label   string `json:"label"`
	Device  string `json:"device"`
	Index   int    `json:"index"`
	Disk    string `json:"disk"`
	Bootme  bool   `json:"bootme"`
	Version string `json:"version,omitempty"`
}

func readSlots() (active string, slots map[string]gptPartition, err error) {
	out, err := exec.Command("gpart", "list").Output()
	if err != nil {
		return "", nil, fmt.Errorf("gpart list: %w", err)
	}
	slots = map[string]gptPartition{}
	for _, p := range parseGpartList(string(out)) {
		switch p.Label {
		case "nasos_a":
			slots["a"] = p
		case "nasos_b":
			slots["b"] = p
		case "nasos":
			// Image mono-slot (avant A/B) : pas de rollback possible.
			if _, ok := slots["a"]; !ok {
				slots["a"] = p
			}
		}
	}
	var booted []string
	for _, name := range []string{"a", "b"} {
		if p, ok := slots[name]; ok && p.Bootme {
			booted = append(booted, name)
		}
	}
	if len(booted) == 0 {
		return "", slots, fmt.Errorf("aucun slot A/B avec l'attribut bootme")
	}
	if len(booted) > 1 {
		return "", slots, fmt.Errorf("plusieurs slots portent bootme (%s) : corriger avec gpart unset/set", strings.Join(booted, ","))
	}
	active = booted[0]
	return active, slots, nil
}

func slotDevice(p gptPartition) string {
	if p.Label != "" {
		return "/dev/gpt/" + p.Label
	}
	return "/dev/" + p.Name
}

func otherSlot(s string) string {
	if s == "a" {
		return "b"
	}
	return "a"
}

// readSlotVersion lit VERSION dans le slot (par /var/nasos s'il est actif,
// sinon en montant la partition en lecture seule).
func readSlotVersion(slot string, p gptPartition, active string) string {
	dev := slotDevice(p)
	if slot == active {
		if data, err := os.ReadFile("/var/nasos/VERSION"); err == nil {
			return strings.TrimSpace(string(data))
		}
	}
	if slot == "a" || slot == "b" {
		if _, err := os.Stat(dev); err != nil {
			return ""
		}
	}
	tmp, err := os.MkdirTemp("", "nas-slot-"+slot+"-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(tmp)
	if out, err := exec.Command("mount", "-t", "ufs", "-o", "ro", dev, tmp).CombinedOutput(); err != nil {
		_ = out
		return ""
	}
	defer func() { _ = exec.Command("umount", tmp).Run() }()
	data, err := os.ReadFile(filepath.Join(tmp, "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// SlotsInfo renvoie le slot actif et l'état des deux slots (API/UI).
func SlotsInfo() (string, []SlotState, error) {
	active, slots, err := readSlots()
	if err != nil {
		return "", nil, err
	}
	var list []SlotState
	for _, name := range []string{"a", "b"} {
		p, ok := slots[name]
		if !ok {
			continue
		}
		list = append(list, SlotState{
			Slot: name, Label: p.Label, Device: slotDevice(p), Index: p.Index,
			Disk: p.Disk, Bootme: p.Bootme, Version: readSlotVersion(name, p, active),
		})
	}
	return active, list, nil
}

// SlotsStatus affiche l'état des slots A/B (actif = bootme).
func SlotsStatus(args []string) error {
	active, slots, err := readSlots()
	if err != nil {
		return err
	}
	jsonOut := false
	for _, a := range args {
		if a == "--json" {
			jsonOut = true
		}
	}
	var list []SlotState
	for _, name := range []string{"a", "b"} {
		p, ok := slots[name]
		if !ok {
			continue
		}
		st := SlotState{Slot: name, Label: p.Label, Device: slotDevice(p), Index: p.Index,
			Disk: p.Disk, Bootme: p.Bootme}
		if jsonOut {
			st.Version = readSlotVersion(name, p, active)
		}
		list = append(list, st)
	}
	if jsonOut {
		data, _ := json.MarshalIndent(map[string]any{
			"active": active, "slots": list,
		}, "", "  ")
		fmt.Println(string(data))
		return nil
	}
	fmt.Printf("slot actif : %s (bootme)\n", active)
	for _, name := range []string{"a", "b"} {
		p, ok := slots[name]
		if !ok {
			fmt.Printf("  %s : absent\n", name)
			continue
		}
		mark := " "
		if name == active {
			mark = "*"
		}
		fmt.Printf("  %s %s : %s (index %d, %s) VERSION %s\n",
			mark, name, slotDevice(p), p.Index, p.Disk, readSlotVersion(name, p, active))
	}
	return nil
}

// slotSwitch bascule l'attribut GPT bootme sur le slot demandé.
func slotSwitch(target string) error {
	switch target {
	case "nasos_a", "a":
		target = "a"
	case "nasos_b", "b":
		target = "b"
	default:
		return fmt.Errorf("slot invalide: %q (attendu a ou b)", target)
	}
	active, slots, err := readSlots()
	if err != nil {
		return err
	}
	p, ok := slots[target]
	if !ok {
		return fmt.Errorf("slot %s absent", target)
	}
	if target == active {
		fmt.Printf("slot %s déjà actif\n", target)
		return nil
	}
	// Sur une clé plus grande que l'image flashée (2 Go vs 1,5 Go), l'en-tête
	// GPT secondaire n'est plus à la fin du disque : gpart refuse alors de
	// modifier la table ([CORRUPT]). `gpart recover` le replace à chaud.
	disk := "/dev/" + p.Disk
	if err := ensureGPT(disk); err != nil {
		return err
	}
	// Nettoie un éventuel bootme résiduel sur les deux slots.
	for _, name := range []string{"a", "b"} {
		if old, ok := slots[name]; ok {
			_ = exec.Command("gpart", "unset", "-a", "bootme", "-i", strconv.Itoa(old.Index), disk).Run()
		}
	}
	if out, err := exec.Command("gpart", "set", "-a", "bootme", "-i", strconv.Itoa(p.Index), disk).CombinedOutput(); err != nil {
		return fmt.Errorf("gpart set bootme: %s: %w", strings.TrimSpace(string(out)), err)
	}
	_ = exec.Command("sync").Run()
	fmt.Printf("slot actif changé : %s -> %s (bootme sur %s) ; redémarrer pour démarrer dessus\n",
		active, target, slotDevice(p))
	return nil
}

// ensureGPT répare l'en-tête GPT secondaire si le support a été agrandi
// depuis le flash de l'image (gpart recover est idempotent et sûr à chaud).
func ensureGPT(disk string) error {
	show, _ := exec.Command("gpart", "show", disk).CombinedOutput()
	if !strings.Contains(string(show), "[CORRUPT]") && !strings.Contains(strings.ToLower(string(show)), "corrupt") {
		return nil
	}
	if out, err := exec.Command("gpart", "recover", disk).CombinedOutput(); err != nil {
		return fmt.Errorf("gpart recover %s: %s: %w", disk, strings.TrimSpace(string(out)), err)
	}
	_ = exec.Command("sync").Run()
	return nil
}

// SlotsSwitch est la commande `nasctl slot-switch a|b`.
func SlotsSwitch(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: nasctl slot-switch a|b")
	}
	return slotSwitch(args[0])
}

// SlotsRollback remet le slot précédent (l'autre slot) comme bootme.
func SlotsRollback(args []string) error {
	active, _, err := readSlots()
	if err != nil {
		return err
	}
	return slotSwitch(otherSlot(active))
}

// ReadFileSHA256 calcule le hash d'un fichier.
func ReadFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// parseChecksum lit un fichier .sha256 (hash seul ou sortie sha256 standard).
func parseChecksum(data string) string {
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i := strings.Index(line, "= "); i >= 0 {
			return strings.TrimSpace(line[i+2:])
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			return fields[0]
		}
	}
	return ""
}

// verifyUpdateChecksum vérifie le sidecar .sha256 s'il existe.
func verifyUpdateChecksum(path string) error {
	sidecar := path + ".sha256"
	data, err := os.ReadFile(sidecar)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	want := parseChecksum(string(data))
	if want == "" {
		return fmt.Errorf("%s: empreinte illisible", sidecar)
	}
	got, err := ReadFileSHA256(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(want, got) {
		return fmt.Errorf("sha256 invalide pour %s (attendu %s, obtenu %s)", path, want, got)
	}
	return nil
}

// streamToDevice décompresse (si .gz) et écrit l'image sur un périphérique.
func streamToDevice(image, dev string) (int64, error) {
	in, err := os.Open(image)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	var reader io.Reader = in
	if strings.HasSuffix(image, ".gz") {
		gz, err := gzip.NewReader(in)
		if err != nil {
			return 0, fmt.Errorf("gzip %s: %w", image, err)
		}
		defer gz.Close()
		reader = gz
	}
	out, err := os.OpenFile(dev, os.O_WRONLY, 0)
	if err != nil {
		return 0, fmt.Errorf("ouverture %s: %w", dev, err)
	}
	n, err := io.Copy(out, bufio.NewReaderSize(reader, 1<<20))
	if err != nil {
		out.Close()
		return n, fmt.Errorf("écriture %s: %w", dev, err)
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return n, err
	}
	return n, out.Close()
}

// verifySlotMount vérifie qu'une partition contient bien un slot complet.
func verifySlotMount(dev string) (string, error) {
	tmp, err := os.MkdirTemp("", "nas-slot-verify-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if out, err := exec.Command("mount", "-t", "ufs", "-o", "ro", dev, tmp).CombinedOutput(); err != nil {
		return "", fmt.Errorf("montage %s: %s: %w", dev, strings.TrimSpace(string(out)), err)
	}
	defer func() { _ = exec.Command("umount", tmp).Run() }()
	for _, f := range []string{"VERSION", "mfsroot.gz", "mdlocal.uzip", "boot/loader.conf", "boot/loader.efi", "boot/loader"} {
		if _, err := os.Stat(filepath.Join(tmp, f)); err != nil {
			return "", fmt.Errorf("image incomplète: %s absent", f)
		}
	}
	data, err := os.ReadFile(filepath.Join(tmp, "VERSION"))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// SlotsUpdate écrit l'image d'update sur le slot inactif, vérifie le résultat,
// et active le slot avec --activate. Le slot actif n'est jamais modifié.
func SlotsUpdate(args []string) error {
	activate := false
	image := ""
	for _, a := range args {
		switch a {
		case "--activate":
			activate = true
		default:
			if image == "" {
				image = a
			} else {
				return fmt.Errorf("argument inattendu: %s", a)
			}
		}
	}
	if image == "" {
		return fmt.Errorf("usage: nasctl slot-update <slot.ufs[.gz]> [--activate]")
	}
	if _, err := os.Stat(image); err != nil {
		return err
	}
	if err := verifyUpdateChecksum(image); err != nil {
		return err
	}
	active, slots, err := readSlots()
	if err != nil {
		return err
	}
	target := otherSlot(active)
	p, ok := slots[target]
	if !ok {
		return fmt.Errorf("slot %s absent de la table GPT", target)
	}
	dev := slotDevice(p)
	if out, _ := exec.Command("mount").Output(); strings.Contains(string(out), " on /dev/") &&
		(strings.Contains(string(out), dev) || strings.Contains(string(out), "/dev/"+p.Name)) {
		return fmt.Errorf("slot %s (%s) est monté : refus d'écrire dessus", target, dev)
	}
	fmt.Printf("écriture de %s sur le slot inactif %s (%s)...\n", image, target, dev)
	n, err := streamToDevice(image, dev)
	if err != nil {
		return err
	}
	_ = exec.Command("sync").Run()
	version, err := verifySlotMount(dev)
	if err != nil {
		return fmt.Errorf("vérification du slot %s échouée (bootme inchangé): %w", target, err)
	}
	fmt.Printf("slot %s écrit : %d octets, VERSION %s\n", target, n, version)
	if !activate {
		fmt.Printf("slot %s prêt mais non activé. Activer : nasctl slot-switch %s (puis reboot)\n", target, target)
		return nil
	}
	return slotSwitch(target)
}
