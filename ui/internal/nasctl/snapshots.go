package nasctl

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

// SnapshotsAuto applique les politiques de snapshots automatiques déclarées
// dans storage.pools[].datasets[].snapshot. Appelé par /etc/cron.d/nas toutes
// les heures (ou à la main sans --now) ; --now ignore l'intervalle.
func SnapshotsAuto(args []string, cfgPath string) error {
	force := false
	for _, a := range args {
		if a == "--now" {
			force = true
		}
	}
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, p := range c.Storage.Pools {
		for _, d := range p.Datasets {
			if !d.Snapshot.Enabled {
				continue
			}
			created, destroyed, err := autoSnapshot(d.Name, d.Snapshot, now, force)
			if err != nil {
				return fmt.Errorf("%s: %w", d.Name, err)
			}
			if created != "" {
				fmt.Printf("%s: snapshot %s\n", d.Name, created)
			}
			for _, snap := range destroyed {
				fmt.Printf("%s: supprimé %s\n", d.Name, snap)
			}
		}
	}
	return nil
}

// autoSnapshot crée et élague les snapshots d'un dataset. Ne touche qu'aux
// snapshots portant le préfixe de la politique.
func autoSnapshot(dataset string, p config.SnapshotPolicy, now time.Time, force bool) (string, []string, error) {
	out, err := runZFS("list", "-H", "-p", "-t", "snapshot", "-o", "name,creation",
		"-s", "creation", "-d", "1", dataset)
	if err != nil {
		return "", nil, err
	}
	prefix := p.EffectivePrefix()
	snaps := parseSnapshots(out, prefix)
	create, destroy := snapshotPlan(snaps, p.EffectiveEveryHours(), p.EffectiveKeep(), now, force)

	created := ""
	if create {
		name := fmt.Sprintf("%s@%s-%s", dataset, prefix, now.UTC().Format("20060102-150405"))
		// Deux passages dans la même seconde (cron + manuel) ne doivent pas
		// échouer : le snapshot existe déjà, on ne recrée pas.
		if !hasSnapshot(snaps, name) {
			if _, err := runZFS("snapshot", name); err != nil {
				return "", nil, err
			}
			created = name
		}
	}
	for _, snap := range destroy {
		if _, err := runZFS("destroy", snap); err != nil {
			return created, destroy, err
		}
	}
	return created, destroy, nil
}

type snapshotInfo struct {
	Name     string
	Creation int64
}

// parseSnapshots lit la sortie de `zfs list -H -p -o name,creation` et ne garde
// que les snapshots du dataset qui portent <prefix>-.
func hasSnapshot(snaps []snapshotInfo, name string) bool {
	for _, s := range snaps {
		if s.Name == name {
			return true
		}
	}
	return false
}

func parseSnapshots(out, prefix string) []snapshotInfo {
	var res []snapshotInfo
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		full := fields[0]
		at := strings.LastIndexByte(full, '@')
		if at < 0 || !strings.HasPrefix(full[at+1:], prefix+"-") {
			continue
		}
		ts, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		res = append(res, snapshotInfo{Name: full, Creation: ts})
	}
	return res
}

// snapshotPlan décide s'il faut créer un snapshot et lesquels supprimer pour
// respecter l'intervalle (en heures) et la rétention (nombre). Les snaps sont
// triés du plus ancien au plus récent.
func snapshotPlan(snaps []snapshotInfo, everyHours, keep int, now time.Time, force bool) (bool, []string) {
	create := force || len(snaps) == 0
	if !create {
		newest := snaps[len(snaps)-1].Creation
		if now.Unix()-newest >= int64(everyHours)*3600 {
			create = true
		}
	}
	// Après création éventuelle, on ne conserve que les `keep` plus récents.
	total := len(snaps)
	if create {
		total++
	}
	var destroy []string
	excess := total - keep
	for i := 0; i < excess && i < len(snaps); i++ {
		destroy = append(destroy, snaps[i].Name)
	}
	return create, destroy
}

func runZFS(args ...string) (string, error) {
	out, err := exec.Command("zfs", args...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("zfs %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}
