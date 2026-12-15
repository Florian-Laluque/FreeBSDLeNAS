package zfs

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

// Plan décrit une opération destructive avant exécution. Le jeton de
// confirmation est lié à son empreinte et à l'état réel du stockage.
type Plan struct {
	Kind    string           `json:"kind"`
	Target  string           `json:"target"`
	Command []string         `json:"command"`
	Disks   []ClassifiedDisk `json:"disks"`
	State   string           `json:"state,omitempty"`
	Labels  []string         `json:"labels,omitempty"`
	Request map[string]any   `json:"-"`
	args    [][]string
}

func (p Plan) Fingerprint() string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\n%s\n%s\n%s\n%s\n%s\n%s", p.Kind, p.Target,
		PlanJSON(p.Command), PlanJSON(p.Disks), p.State, PlanJSON(p.Labels), PlanJSON(p.Request))
	for _, args := range p.args {
		_, _ = fmt.Fprintf(h, "\n%q", args)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func clonePlan(p Plan) Plan {
	out := p
	out.Command = append([]string(nil), p.Command...)
	out.Labels = append([]string(nil), p.Labels...)
	out.Disks = append([]ClassifiedDisk(nil), p.Disks...)
	for i := range out.Disks {
		out.Disks[i].Partitions = append([]PartitionInfo(nil), p.Disks[i].Partitions...)
	}
	out.args = make([][]string, len(p.args))
	for i := range p.args {
		out.args[i] = append([]string(nil), p.args[i]...)
	}
	out.Request = cloneRequest(p.Request)
	return out
}

func cloneRequest(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch x := v.(type) {
		case []config.Vdev:
			cp := make([]config.Vdev, len(x))
			for i := range x {
				cp[i] = x[i]
				cp[i].Disks = append([]string(nil), x[i].Disks...)
			}
			out[k] = cp
		case []string:
			out[k] = append([]string(nil), x...)
		default:
			out[k] = v
		}
	}
	return out
}

type confirmationEntry struct {
	Plan    Plan
	Expires time.Time
}

// ConfirmationStore garde les jetons en mémoire : un redémarrage de l'UI les
// invalide, ce qui est préférable à des confirmations persistantes.
type ConfirmationStore struct {
	mu     sync.Mutex
	tokens map[string]confirmationEntry
	ttl    time.Duration
	now    func() time.Time
	max    int
}

func NewConfirmationStore(ttl time.Duration) *ConfirmationStore {
	return &ConfirmationStore{tokens: map[string]confirmationEntry{}, ttl: ttl, now: time.Now, max: 128}
}

func (s *ConfirmationStore) purgeLocked() {
	now := s.now()
	for token, entry := range s.tokens {
		if !now.Before(entry.Expires) {
			delete(s.tokens, token)
		}
	}
}

func (s *ConfirmationStore) Issue(plan Plan) (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked()
	if len(s.tokens) >= s.max {
		var oldest string
		var oldestTime time.Time
		for token, entry := range s.tokens {
			if oldest == "" || entry.Expires.Before(oldestTime) {
				oldest, oldestTime = token, entry.Expires
			}
		}
		delete(s.tokens, oldest)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand ne doit pas échouer sur FreeBSD ; Issue ne peut pas le
		// signaler sans changer toute l'API, le token vide sera refusé.
		return "", time.Time{}
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	expires := s.now().Add(s.ttl)
	s.tokens[token] = confirmationEntry{Plan: clonePlan(plan), Expires: expires}
	return token, expires
}

func (s *ConfirmationStore) Peek(token string) (Plan, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.tokens[token]
	if !ok {
		return Plan{}, false
	}
	if !s.now().Before(entry.Expires) {
		delete(s.tokens, token)
		return Plan{}, false
	}
	return clonePlan(entry.Plan), true
}

func (s *ConfirmationStore) Consume(token string, plan Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.tokens[token]
	if !ok {
		return fmt.Errorf("jeton de confirmation inconnu, expiré ou déjà utilisé")
	}
	if !s.now().Before(entry.Expires) {
		delete(s.tokens, token)
		return fmt.Errorf("jeton de confirmation expiré")
	}
	if subtle.ConstantTimeCompare([]byte(entry.Plan.Fingerprint()), []byte(plan.Fingerprint())) != 1 {
		return fmt.Errorf("l'état du stockage a changé depuis l'aperçu ; recommencez la confirmation")
	}
	delete(s.tokens, token)
	return nil
}

var datasetNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*(/[A-Za-z0-9][A-Za-z0-9_.-]*)+$`)
var snapshotNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*(/[A-Za-z0-9][A-Za-z0-9_.-]*)+@[A-Za-z0-9][A-Za-z0-9_.:-]*$`)

func shellQuote(s string) string {
	if s != "" {
		safe := true
		for _, r := range s {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./:@%+=,-", r)) {
				safe = false
				break
			}
		}
		if safe {
			return s
		}
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func commandLines(args [][]string) []string {
	out := make([]string, 0, len(args))
	for _, cmd := range args {
		quoted := make([]string, len(cmd))
		for i := range cmd {
			quoted[i] = shellQuote(cmd[i])
		}
		out = append(out, strings.Join(quoted, " "))
	}
	return out
}

func validMountpoint(mp string) bool {
	return strings.HasPrefix(mp, "/mnt/") && mp != "/mnt/" && !strings.Contains(mp, "..")
}

func poolState(name string) (string, error) {
	out, err := run("zpool", "status", "-P", name)
	if err != nil {
		return "", fmt.Errorf("pool %s indisponible: %s: %w", name, out, err)
	}
	return out, nil
}

func poolExists(name string) bool {
	out, err := run("zpool", "list", "-H", "-o", "name")
	if err == nil {
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) == name {
				return true
			}
		}
	}
	importOut, _ := run("zpool", "import")
	for _, p := range parseImport(importOut) {
		if p.Name == name {
			return true
		}
	}
	return false
}

func allLabels(all []ClassifiedDisk) map[string]string {
	out := map[string]string{}
	for _, d := range all {
		for _, p := range d.Partitions {
			if p.Label != "" {
				out[p.Label] = d.Name
			}
		}
	}
	return out
}

// planDiskLabel prépare les commandes GPT nécessaires et renvoie le label stable.
func planDiskLabel(d ClassifiedDisk, labelBase string, used map[string]string) (string, [][]string, error) {
	if d.State != StateEmpty && d.State != StateEmptyZFSPartition {
		return "", nil, fmt.Errorf("disque %s non ajoutable: %s (%s)", d.Name, d.State, d.Reason)
	}
	dev := "/dev/" + d.Name
	var commands [][]string
	if len(d.Partitions) == 1 && strings.Contains(d.Partitions[0].Type, "freebsd-zfs") {
		label := d.Partitions[0].Label
		if label == "" {
			label = labelBase
			if owner, ok := used[label]; ok && owner != d.Name {
				return "", nil, fmt.Errorf("label GPT %s déjà utilisé par %s", label, owner)
			}
			// gpart modify attend l'index et le geom, pas le provider.
			index := strings.TrimPrefix(d.Partitions[0].Provider, d.Name+"p")
			if index == d.Partitions[0].Provider || index == "" {
				return "", nil, fmt.Errorf("index GPT introuvable pour %s", d.Partitions[0].Provider)
			}
			commands = append(commands, []string{"gpart", "modify", "-i", index, "-l", label, dev})
		} else if owner, ok := used[label]; ok && owner != d.Name {
			return "", nil, fmt.Errorf("label GPT %s ambigu, utilisé par %s et %s", label, owner, d.Name)
		}
		return label, commands, nil
	}
	if len(d.Partitions) != 0 {
		return "", nil, fmt.Errorf("disque %s n'est pas vide: %d partition(s)", d.Name, len(d.Partitions))
	}
	label := labelBase
	if owner, ok := used[label]; ok {
		return "", nil, fmt.Errorf("label GPT %s déjà utilisé par %s", label, owner)
	}
	if !d.HasGPT {
		commands = append(commands, []string{"gpart", "create", "-s", "GPT", dev})
	}
	commands = append(commands, []string{"gpart", "add", "-t", "freebsd-zfs", "-l", label, dev})
	return label, commands, nil
}

// PlanPoolCreate construit l'aperçu complet d'une création de pool.
func PlanPoolCreate(name, mountpoint string, vdevs []config.Vdev) (Plan, error) {
	if err := ValidateCreate(name, vdevs); err != nil {
		return Plan{}, err
	}
	if mountpoint == "" {
		mountpoint = "/mnt/" + name
	}
	if !validMountpoint(mountpoint) {
		return Plan{}, fmt.Errorf("mountpoint invalide: %s (attendu /mnt/...)", mountpoint)
	}
	if poolExists(name) {
		return Plan{}, fmt.Errorf("un pool nommé %s existe déjà ou est importable", name)
	}
	all, err := ClassifyAll()
	if err != nil {
		return Plan{}, err
	}
	usedLabels := allLabels(all)
	plan := Plan{Kind: "pool_create", Target: name, Request: map[string]any{"name": name, "mountpoint": mountpoint, "vdevs": vdevs}}
	seenDisks := map[string]bool{}
	seenLabels := map[string]bool{}
	var vdevArgs []string
	index := 0
	for _, v := range vdevs {
		kind := strings.ToLower(v.Type)
		if kind != "stripe" && kind != "disk" {
			vdevArgs = append(vdevArgs, kind)
		}
		for _, disk := range v.Disks {
			d, err := findClassified(all, disk)
			if err != nil {
				return Plan{}, err
			}
			if seenDisks[d.Name] {
				return Plan{}, fmt.Errorf("disque utilisé plusieurs fois: %s", d.Name)
			}
			seenDisks[d.Name] = true
			label, commands, err := planDiskLabel(d, fmt.Sprintf("%s-%d", name, index), usedLabels)
			if err != nil {
				return Plan{}, err
			}
			if seenLabels[label] {
				return Plan{}, fmt.Errorf("label GPT dupliqué: %s", label)
			}
			seenLabels[label] = true
			plan.Disks = append(plan.Disks, d)
			plan.Labels = append(plan.Labels, label)
			plan.args = append(plan.args, commands...)
			vdevArgs = append(vdevArgs, "/dev/gpt/"+label)
			index++
		}
	}
	// -O (majuscule) pose une propriété du dataset racine. -o ne concerne que
	// les propriétés du pool et refuse mountpoint.
	plan.args = append(plan.args, []string{"zpool", "create", "-o", "cachefile=none", "-O", "mountpoint=" + mountpoint, name})
	plan.args[len(plan.args)-1] = append(plan.args[len(plan.args)-1], vdevArgs...)
	plan.Command = commandLines(plan.args)
	plan.State = PlanJSON(plan.Disks)
	return plan, nil
}

func poolUsesDisk(status string, d ClassifiedDisk) bool {
	if exactDeviceRef(status, d.Name) {
		return true
	}
	if d.Label != "" && exactDeviceRef(status, d.Label) {
		return true
	}
	for _, p := range d.Partitions {
		if exactDeviceRef(status, p.Provider) || (p.Label != "" && exactDeviceRef(status, p.Label)) {
			return true
		}
	}
	return false
}

// oldDevicePath réutilise le chemin exact affiché par `zpool status -P` :
// c'est la seule source fiable pour un disque ou une partition sans label.
func oldDevicePath(status string, d ClassifiedDisk, requested string) string {
	for _, line := range strings.Split(status, "\n") {
		for _, field := range strings.Fields(line) {
			field = strings.Trim(field, "(),")
			if !strings.HasPrefix(field, "/dev/") {
				continue
			}
			base := strings.TrimPrefix(field, "/dev/")
			if base == d.Name || base == requested || (d.Label != "" && base == "gpt/"+d.Label) {
				return field
			}
			for _, p := range d.Partitions {
				if base == p.Provider || (p.Label != "" && base == "gpt/"+p.Label) {
					return field
				}
			}
		}
	}
	if d.Label != "" {
		return "/dev/gpt/" + d.Label
	}
	for _, p := range d.Partitions {
		if p.Provider == requested || strings.HasSuffix(requested, "p"+p.Provider) {
			return "/dev/" + p.Provider
		}
	}
	return "/dev/" + d.Name
}

// PlanPoolTool construit l'aperçu d'une action de pool et valide les nouveaux
// disques avant tout écriture.
func PlanPoolTool(name, action, device, newDevice string) (Plan, error) {
	if !poolNameRE.MatchString(name) {
		return Plan{}, fmt.Errorf("nom de pool invalide: %q", name)
	}
	action = strings.ToLower(action)
	allowed := map[string]bool{
		"status": true, "history": true, "scrub": true, "online": true, "clear": true,
		"offline": true, "replace": true, "attach": true, "detach": true, "add": true, "remove": true, "export": true,
	}
	if !allowed[action] {
		return Plan{}, fmt.Errorf("action non autorisée: %q", action)
	}
	state, err := poolState(name)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{Kind: "pool_tool", Target: name, State: state, Request: map[string]any{
		"name": name, "action": action, "device": device, "new_device": newDevice,
	}}
	// Seules les actions qui touchent un disque ont besoin de la classification
	// complète (scrub, clear, status, history et export n'en dépendent pas).
	needsDisks := map[string]bool{
		"offline": true, "online": true, "replace": true, "attach": true,
		"detach": true, "remove": true, "add": true,
	}[action]
	var all []ClassifiedDisk
	if needsDisks {
		all, err = ClassifyAll()
		if err != nil {
			return Plan{}, err
		}
	}
	usedLabels := allLabels(all)
	seenNew := map[string]bool{}

	resolveOld := func(value string) (ClassifiedDisk, string, error) {
		if value == "" {
			return ClassifiedDisk{}, "", fmt.Errorf("device requis")
		}
		d, err := findClassified(all, value)
		if err != nil {
			return ClassifiedDisk{}, "", err
		}
		if d.State != StateZFSMember || !poolUsesDisk(state, d) {
			return ClassifiedDisk{}, "", fmt.Errorf("le disque %s n'appartient pas au pool %s", value, name)
		}
		return d, oldDevicePath(state, d, value), nil
	}

	addNew := func(value, labelBase string) (string, error) {
		d, err := findClassified(all, value)
		if err != nil {
			return "", err
		}
		if seenNew[d.Name] {
			return "", fmt.Errorf("nouveau disque utilisé plusieurs fois: %s", d.Name)
		}
		seenNew[d.Name] = true
		label, commands, err := planDiskLabel(d, labelBase, usedLabels)
		if err != nil {
			return "", err
		}
		usedLabels[label] = d.Name
		plan.Disks = append(plan.Disks, d)
		plan.Labels = append(plan.Labels, label)
		plan.args = append(plan.args, commands...)
		return "/dev/gpt/" + label, nil
	}

	var zpoolArgs []string
	switch action {
	case "status", "history":
		zpoolArgs = []string{action, name}
	case "scrub", "clear":
		zpoolArgs = []string{action, name}
	case "online", "offline":
		d, path, err := resolveOld(device)
		if err != nil {
			return Plan{}, err
		}
		plan.Disks = append(plan.Disks, d)
		zpoolArgs = []string{action, name, path}
	case "replace", "attach":
		d, path, err := resolveOld(device)
		if err != nil {
			return Plan{}, err
		}
		plan.Disks = append(plan.Disks, d)
		if newDevice == "" {
			return Plan{}, fmt.Errorf("new_device requis")
		}
		newPath, err := addNew(newDevice, name+"-"+newDevice)
		if err != nil {
			return Plan{}, err
		}
		zpoolArgs = []string{action, name, path, newPath}
	case "detach", "remove":
		d, path, err := resolveOld(device)
		if err != nil {
			return Plan{}, err
		}
		plan.Disks = append(plan.Disks, d)
		zpoolArgs = []string{action, name, path}
	case "add":
		if newDevice == "" {
			return Plan{}, fmt.Errorf("new_device requis (virgules acceptées)")
		}
		zpoolArgs = []string{action, name}
		for _, value := range strings.Split(newDevice, ",") {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			newPath, err := addNew(value, name+"-"+value)
			if err != nil {
				return Plan{}, err
			}
			zpoolArgs = append(zpoolArgs, newPath)
		}
	case "export":
		zpoolArgs = []string{action, name}
	}
	plan.args = append(plan.args, append([]string{"zpool"}, zpoolArgs...))
	plan.Command = commandLines(plan.args)
	return plan, nil
}

func datasetType(name string) (string, error) {
	out, err := run("zfs", "get", "-H", "-o", "value", "type", name)
	if err != nil {
		return "", fmt.Errorf("dataset %s introuvable: %s: %w", name, out, err)
	}
	return strings.TrimSpace(out), nil
}

// PlanDatasetDelete refuse le dataset racine, les enfants et les snapshots pour
// éviter toute suppression récursive implicite.
func PlanDatasetDelete(name string) (Plan, error) {
	if !datasetNameRE.MatchString(name) {
		return Plan{}, fmt.Errorf("dataset invalide: %q", name)
	}
	kind, err := datasetType(name)
	if err != nil {
		return Plan{}, err
	}
	if kind != "filesystem" && kind != "volume" {
		return Plan{}, fmt.Errorf("%s n'est pas un dataset supprimable", name)
	}
	out, err := run("zfs", "list", "-r", "-H", "-o", "name,type,used,available", name)
	if err != nil {
		return Plan{}, fmt.Errorf("lecture %s: %w", name, err)
	}
	if len(strings.Split(strings.TrimSpace(out), "\n")) > 1 {
		return Plan{}, fmt.Errorf("%s contient des enfants ; supprimez-les explicitement d'abord", name)
	}
	snaps, _ := run("zfs", "list", "-r", "-t", "snapshot", "-H", "-o", "name", name)
	if strings.TrimSpace(snaps) != "" {
		return Plan{}, fmt.Errorf("%s possède des snapshots ; supprimez-les explicitement d'abord", name)
	}
	return Plan{Kind: "dataset_delete", Target: name, State: out, Command: []string{"zfs destroy " + shellQuote(name)},
		Request: map[string]any{"name": name}, args: [][]string{{"zfs", "destroy", name}}}, nil
}

func PlanVolumeDelete(name string) (Plan, error) {
	if !datasetNameRE.MatchString(name) {
		return Plan{}, fmt.Errorf("volume invalide: %q", name)
	}
	kind, err := datasetType(name)
	if err != nil {
		return Plan{}, err
	}
	if kind != "volume" {
		return Plan{}, fmt.Errorf("%s n'est pas un volume", name)
	}
	out, err := run("zfs", "list", "-r", "-H", "-o", "name,type,used,available", name)
	if err != nil {
		return Plan{}, err
	}
	return Plan{Kind: "volume_delete", Target: name, State: out, Command: []string{"zfs destroy " + shellQuote(name)},
		Request: map[string]any{"name": name}, args: [][]string{{"zfs", "destroy", name}}}, nil
}

func planSnapshot(name, kind string) (Plan, error) {
	if !snapshotNameRE.MatchString(name) {
		return Plan{}, fmt.Errorf("snapshot invalide: %q", name)
	}
	out, err := run("zfs", "list", "-t", "snapshot", "-H", "-o", "name,creation", name)
	if err != nil || strings.TrimSpace(out) == "" {
		return Plan{}, fmt.Errorf("snapshot %s introuvable", name)
	}
	action := "destroy"
	if kind == "snapshot_rollback" {
		action = "rollback"
	}
	return Plan{Kind: kind, Target: name, State: out, Command: []string{"zfs " + action + " " + shellQuote(name)},
		Request: map[string]any{"name": name}, args: [][]string{{"zfs", action, name}}}, nil
}

func PlanSnapshotDelete(name string) (Plan, error)   { return planSnapshot(name, "snapshot_delete") }
func PlanSnapshotRollback(name string) (Plan, error) { return planSnapshot(name, "snapshot_rollback") }

// PlanPoolImportForce isole l'import -f, qui ne doit jamais être un effet de bord.
func PlanPoolImportForce(name, newName string) (Plan, error) {
	if !poolNameRE.MatchString(name) {
		return Plan{}, fmt.Errorf("nom de pool invalide: %q", name)
	}
	if newName != "" && !poolNameRE.MatchString(newName) {
		return Plan{}, fmt.Errorf("nouveau nom invalide: %q", newName)
	}
	out, err := run("zpool", "import")
	if err != nil {
		return Plan{}, fmt.Errorf("détection des pools: %w", err)
	}
	var found *DetectedPool
	for _, p := range parseImport(out) {
		if p.Name == name {
			cp := p
			found = &cp
			break
		}
	}
	if found == nil {
		return Plan{}, fmt.Errorf("pool importable introuvable: %s", name)
	}
	args := []string{"zpool", "import", "-f", "-o", "cachefile=none", name}
	if newName != "" {
		args = append(args, newName)
	}
	return Plan{Kind: "pool_import_force", Target: name, State: PlanJSON(found), Command: commandLines([][]string{args}),
		Request: map[string]any{"name": name, "new_name": newName}, args: [][]string{args}}, nil
}

// ExecutePlan revalide l'état juste avant l'exécution. Les commandes ont été
// construites par le serveur et ne proviennent jamais directement du client.
func ExecutePlan(plan Plan) (string, error) {
	if plan.Kind == "" || len(plan.args) == 0 {
		return "", fmt.Errorf("plan d'opération vide")
	}
	if err := validatePlan(plan); err != nil {
		return "", err
	}
	var outputs []string
	for _, args := range plan.args {
		out, err := run(args[0], args[1:]...)
		if out != "" {
			outputs = append(outputs, out)
		}
		if err != nil {
			return strings.Join(outputs, "\n"), fmt.Errorf("%s: %s: %w", strings.Join(args, " "), out, err)
		}
	}
	return strings.Join(outputs, "\n"), nil
}

func validatePlan(plan Plan) error {
	for _, expected := range plan.Disks {
		current, err := ClassifyDisk(expected.Name)
		if err != nil {
			return err
		}
		if current.Fingerprint != expected.Fingerprint || current.State != expected.State {
			return fmt.Errorf("empreinte du disque %s a changé depuis l'aperçu", expected.Name)
		}
	}
	var current Plan
	var err error
	switch plan.Kind {
	case "pool_create":
		vdevs, _ := plan.Request["vdevs"].([]config.Vdev)
		current, err = PlanPoolCreate(plan.Target, stringValue(plan.Request["mountpoint"]), vdevs)
	case "pool_tool":
		current, err = PlanPoolTool(plan.Target, stringValue(plan.Request["action"]), stringValue(plan.Request["device"]), stringValue(plan.Request["new_device"]))
	case "dataset_delete":
		current, err = PlanDatasetDelete(plan.Target)
	case "volume_delete":
		current, err = PlanVolumeDelete(plan.Target)
	case "snapshot_delete":
		current, err = PlanSnapshotDelete(plan.Target)
	case "snapshot_rollback":
		current, err = PlanSnapshotRollback(plan.Target)
	case "pool_import_force":
		current, err = PlanPoolImportForce(plan.Target, stringValue(plan.Request["new_name"]))
	default:
		return fmt.Errorf("opération inconnue: %s", plan.Kind)
	}
	if err != nil {
		return err
	}
	if current.Fingerprint() != plan.Fingerprint() {
		return fmt.Errorf("l'état du stockage a changé depuis l'aperçu ; recommencez la confirmation")
	}
	return nil
}

func stringValue(v any) string {
	s, _ := v.(string)
	return s
}
