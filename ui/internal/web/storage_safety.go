package web

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/zfs"
)

var errConfirmationRequired = errors.New("confirmation opérateur obligatoire")

type storageGuard struct {
	cfgPath       string
	confirmations *zfs.ConfirmationStore
	audit         *auditLogger
}

func newStorageGuard(cfgPath string) *storageGuard {
	path := os.Getenv("NAS_AUDIT_LOG")
	if path == "" {
		path = "/var/log/nas-audit.log"
	}
	return &storageGuard{
		cfgPath:       cfgPath,
		confirmations: zfs.NewConfirmationStore(5 * time.Minute),
		audit:         &auditLogger{path: path},
	}
}

type auditEvent struct {
	Time         string               `json:"time"`
	Event        string               `json:"event"`
	Remote       string               `json:"remote"`
	Kind         string               `json:"kind"`
	Target       string               `json:"target"`
	TokenHash    string               `json:"token_hash,omitempty"`
	Confirmation string               `json:"confirmation,omitempty"`
	Command      []string             `json:"command,omitempty"`
	Disks        []zfs.ClassifiedDisk `json:"disks,omitempty"`
	Error        string               `json:"error,omitempty"`
}

type auditLogger struct {
	mu   sync.Mutex
	path string
}

func (a *auditLogger) Record(event auditEvent) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	event.Time = time.Now().UTC().Format(time.RFC3339Nano)
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return i18n.Errorf("ouverture du journal d'audit: %w", err)
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(event); err != nil {
		return i18n.Errorf("écriture du journal d'audit: %w", err)
	}
	if err := f.Sync(); err != nil {
		return i18n.Errorf("sync du journal d'audit: %w", err)
	}
	return nil
}

func tokenHash(token string) string {
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return fmt.Sprintf("%x", sum)
}

func (g *storageGuard) buildPlan(kind string, v values, pool string, c *config.Config) (zfs.Plan, error) {
	switch kind {
	case "pool_create":
		vdevs, err := v.Vdevs()
		if err != nil {
			return zfs.Plan{}, err
		}
		return zfs.PlanPoolCreate(v.Get("name"), v.Get("mountpoint"), vdevs)
	case "pool_tool":
		name := v.Get("name")
		if name == "" {
			name = v.Get("pool")
		}
		if name == "" {
			name = pool
		}
		return zfs.PlanPoolTool(name, v.Get("action"), v.Get("device"), v.Get("new_device"))
	case "dataset_delete":
		return zfs.PlanDatasetDelete(v.Get("name"))
	case "volume_delete":
		name := v.Get("name")
		if c != nil {
			for _, target := range c.Services.ISCSI.Targets {
				if target.Zvol == name {
					return zfs.Plan{}, i18n.Errorf("volume utilisé par une cible iSCSI: %s", name)
				}
			}
		}
		return zfs.PlanVolumeDelete(name)
	case "snapshot_delete":
		return zfs.PlanSnapshotDelete(v.Get("name"))
	case "snapshot_rollback":
		return zfs.PlanSnapshotRollback(v.Get("name"))
	case "pool_import_force":
		return zfs.PlanPoolImportForce(v.Get("name"), v.Get("new_name"))
	default:
		return zfs.Plan{}, i18n.Errorf("opération inconnue: %q", kind)
	}
}

func (g *storageGuard) preview(w http.ResponseWriter, r *http.Request) {
	v, isJSON, err := apiValues(r)
	if err != nil {
		apiFail(w, r, isJSON, "/storage", err)
		return
	}
	c, err := loadConfig(g.cfgPath)
	if err != nil {
		apiFail(w, r, isJSON, "/storage", err)
		return
	}
	kind := v.Get("kind")
	plan, err := g.buildPlan(kind, v, "", c)
	if err != nil {
		apiFail(w, r, isJSON, "/storage", err)
		return
	}
	token, expires := g.confirmations.Issue(plan)
	if token == "" {
		apiFail(w, r, isJSON, "/storage", i18n.Errorf("impossible de générer le jeton de confirmation"))
		return
	}
	_ = g.audit.Record(auditEvent{
		Event: "preview", Remote: r.RemoteAddr, Kind: plan.Kind, Target: plan.Target,
		TokenHash: tokenHash(token), Command: plan.Command, Disks: plan.Disks,
	})
	if isJSON {
		writeJSON(w, map[string]any{
			"ok": true,
			"data": map[string]any{
				"kind": plan.Kind, "target": plan.Target, "command": plan.Command,
				"disks": plan.Disks, "state": plan.State, "labels": plan.Labels,
				"token": token, "expires_at": expires, "confirmation": plan.Target,
			},
		})
		return
	}
	render(w, r, "confirm.html", struct {
		Plan         zfs.Plan
		Token        string
		Expires      time.Time
		Confirmation string
	}{plan, token, expires, plan.Target})
}

func requestToken(v values, r *http.Request) string {
	if token := v.Get("token"); token != "" {
		return token
	}
	if token := r.URL.Query().Get("token"); token != "" {
		return token
	}
	return r.Header.Get("X-Confirmation-Token")
}

func (g *storageGuard) deny(r *http.Request, kind, target, token string, err error) error {
	_ = g.audit.Record(auditEvent{
		Event: "execute_denied", Remote: r.RemoteAddr, Kind: kind, Target: target,
		TokenHash: tokenHash(token), Error: err.Error(),
	})
	return err
}

func (g *storageGuard) executeExpected(w http.ResponseWriter, r *http.Request, v values, token, kind, target string, isJSON bool) error {
	if token == "" {
		return g.deny(r, kind, target, "", i18n.Errorf("%w : obtenez un jeton via /api/v1/storage/preview", errConfirmationRequired))
	}
	stored, ok := g.confirmations.Peek(token)
	if !ok {
		return g.deny(r, kind, target, token, i18n.Errorf("%w : jeton inconnu, expiré ou déjà utilisé", errConfirmationRequired))
	}
	if kind != "" && stored.Kind != kind {
		return g.deny(r, kind, target, token, i18n.Errorf("jeton prévu pour %s, pas pour %s", stored.Kind, kind))
	}
	if target != "" && stored.Target != target {
		return g.deny(r, kind, target, token, i18n.Errorf("jeton prévu pour %s, pas pour %s", stored.Target, target))
	}
	return g.executeToken(w, r, v, token, isJSON)
}

func (g *storageGuard) executeToken(w http.ResponseWriter, r *http.Request, v values, token string, isJSON bool) error {
	if token == "" {
		return g.deny(r, "", "", "", i18n.Errorf("%w : obtenez un jeton via /api/v1/storage/preview", errConfirmationRequired))
	}
	stored, ok := g.confirmations.Peek(token)
	if !ok {
		return g.deny(r, "", "", token, i18n.Errorf("%w : jeton inconnu, expiré ou déjà utilisé", errConfirmationRequired))
	}
	if !v.Bool("confirm") {
		return g.deny(r, stored.Kind, stored.Target, token, i18n.Errorf("case de confirmation obligatoire"))
	}
	if v.Get("confirmation") != stored.Target {
		return g.deny(r, stored.Kind, stored.Target, token, i18n.Errorf("saisissez exactement le nom de la cible pour confirmer: %s", stored.Target))
	}
	c, err := loadConfig(g.cfgPath)
	if err != nil {
		return err
	}
	rebuilt, err := g.buildPlan(stored.Kind, values{stored.Request}, "", c)
	if err != nil {
		return err
	}
	started := auditEvent{
		Event: "execute_started", Remote: r.RemoteAddr, Kind: stored.Kind, Target: stored.Target,
		TokenHash: tokenHash(token), Confirmation: v.Get("confirmation"), Command: stored.Command, Disks: stored.Disks,
	}
	if err := g.audit.Record(started); err != nil {
		return i18n.Errorf("audit obligatoire avant écriture: %w", err)
	}
	if err := g.confirmations.Consume(token, rebuilt); err != nil {
		_ = g.audit.Record(auditEvent{Event: "execute_denied", Remote: r.RemoteAddr, Kind: stored.Kind, Target: stored.Target, TokenHash: tokenHash(token), Error: err.Error()})
		return err
	}
	out, execErr := zfs.ExecutePlan(rebuilt)
	if execErr != nil {
		_ = g.audit.Record(auditEvent{Event: "execute_failed", Remote: r.RemoteAddr, Kind: stored.Kind, Target: stored.Target, TokenHash: tokenHash(token), Error: execErr.Error()})
		return i18n.Errorf("%s: %w", out, execErr)
	}

	if err := g.persistPlan(c, rebuilt); err != nil {
		_ = g.audit.Record(auditEvent{Event: "config_save_failed", Remote: r.RemoteAddr, Kind: stored.Kind, Target: stored.Target, TokenHash: tokenHash(token), Error: err.Error()})
		return i18n.Errorf("opération ZFS réussie mais configuration non persistée: %w", err)
	}
	if err := g.audit.Record(auditEvent{Event: "execute_succeeded", Remote: r.RemoteAddr, Kind: stored.Kind, Target: stored.Target, TokenHash: tokenHash(token)}); err != nil {
		return i18n.Errorf("opération réussie mais audit final en échec: %w", err)
	}
	apiWrite(w, r, isJSON, "/storage", map[string]any{"output": out, "target": stored.Target})
	return nil
}

func (g *storageGuard) persistPlan(c *config.Config, plan zfs.Plan) error {
	switch plan.Kind {
	case "pool_create":
		name := plan.Target
		if poolIndex(c, name) >= 0 {
			return i18n.Errorf("pool déjà déclaré: %s", name)
		}
		vdevs, _ := plan.Request["vdevs"].([]config.Vdev)
		c.Storage.Pools = append(c.Storage.Pools, config.Pool{
			Name: name, Mountpoint: stringValue(plan.Request["mountpoint"]), Vdevs: vdevs,
		})
		if c.Storage.Pool == "" {
			c.Storage.Pool = name
		}
		return saveConfig(g.cfgPath, c)
	case "dataset_delete":
		pool := strings.Split(plan.Target, "/")[0]
		removeDataset(c, pool, plan.Target)
		return saveConfig(g.cfgPath, c)
	case "pool_import_force":
		name := plan.Target
		if newName := stringValue(plan.Request["new_name"]); newName != "" {
			name = newName
		}
		if poolIndex(c, name) < 0 {
			datasets, err := zfs.Datasets(name)
			if err != nil {
				return err
			}
			pool := config.Pool{Name: name, Mountpoint: "/mnt/" + name}
			for _, d := range datasets {
				if d.Name == name {
					continue
				}
				mp := d.Mountpoint
				if mp == "" || !strings.HasPrefix(mp, "/mnt/") {
					mp = "/mnt/" + d.Name
				}
				pool.Datasets = append(pool.Datasets, config.Dataset{Name: d.Name, Mountpoint: mp})
			}
			c.Storage.Pools = append(c.Storage.Pools, pool)
		}
		if c.Storage.Pool == "" {
			c.Storage.Pool = name
		}
		return saveConfig(g.cfgPath, c)
	default:
		return nil
	}
}

func stringValue(v any) string {
	s, _ := v.(string)
	return s
}
