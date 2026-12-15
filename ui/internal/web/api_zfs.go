package web

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/zfs"
)

var (
	compressionRE = regexp.MustCompile(`^(off|on|lz4|lzjb|zle|gzip(-[1-9])?|zstd(-([1-9]|1[0-9]))?)$`)
	sizeRE        = regexp.MustCompile(`^[0-9]+([KMGTPE]?)$`)
	blocksizeRE   = regexp.MustCompile(`^[0-9]+([KM]?)$`)
)

func validCompression(value string) bool { return compressionRE.MatchString(value) }
func validSize(value string) bool        { return value == "none" || sizeRE.MatchString(value) }

// validateProperty limite les propriétés modifiables depuis l'API. Sans liste
// blanche, un appel authentifié pourrait changer n'importe quelle propriété
// ZFS, y compris celles qui cassent le montage des partages.
func validateProperty(property, value string) error {
	switch property {
	case "compression":
		if !validCompression(value) {
			return i18n.Errorf("compression invalide: %q", value)
		}
	case "quota":
		if !validSize(value) {
			return i18n.Errorf("quota invalide: %q (ex. 100G ou none)", value)
		}
	case "readonly", "atime":
		if value != "on" && value != "off" {
			return i18n.Errorf("%s attend on ou off", property)
		}
	case "mountpoint":
		if value != "none" && value != "legacy" &&
			(!strings.HasPrefix(value, "/mnt/") || strings.Contains(value, "..")) {
			return i18n.Errorf("mountpoint invalide: %q (attendu /mnt/..., none ou legacy)", value)
		}
	default:
		return i18n.Errorf("propriété non autorisée: %q", property)
	}
	return nil
}

func registerZFSAPI(mux *http.ServeMux, cfgPath string) {
	guard := newStorageGuard(cfgPath)
	mux.HandleFunc("POST /api/v1/storage/preview", guard.preview)
	mux.HandleFunc("POST /api/v1/storage/execute", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := guard.executeToken(w, r, v, requestToken(v, r), isJSON); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
		}
	})

	mux.HandleFunc("GET /api/v1/disks", func(w http.ResponseWriter, r *http.Request) {
		disks, err := zfs.DisksInfo()
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, disks)
	})

	mux.HandleFunc("GET /api/v1/pools/info", func(w http.ResponseWriter, r *http.Request) {
		pools, err := zfs.PoolsInfo()
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, pools)
	})

	mux.HandleFunc("GET /api/v1/pools/detected", func(w http.ResponseWriter, r *http.Request) {
		pools, err := zfs.Detected()
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, pools)
	})

	mux.HandleFunc("POST /api/v1/pools/create", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if token := requestToken(v, r); token != "" {
			if err := guard.executeExpected(w, r, v, token, "pool_create", "", isJSON); err != nil {
				apiFail(w, r, isJSON, "/storage", err)
			}
			return
		}
		apiFail(w, r, isJSON, "/storage",
			i18n.Errorf("%w : obtenez un jeton via /api/v1/storage/preview", errConfirmationRequired))
	})

	mux.HandleFunc("POST /api/v1/pools/import", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		name := v.Get("pool")
		if name == "" {
			name = v.Get("name")
		}
		if v.Bool("force") {
			if token := requestToken(v, r); token != "" {
				if err := guard.executeExpected(w, r, v, token, "pool_import_force", name, isJSON); err != nil {
					apiFail(w, r, isJSON, "/storage", err)
				}
				return
			}
			apiFail(w, r, isJSON, "/storage",
				i18n.Errorf("%w : import -f via /api/v1/storage/preview", errConfirmationRequired))
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := importPool(c, name, v.Get("new_name")); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		apiWrite(w, r, isJSON, "/storage", map[string]any{"imported": name})
	})

	mux.HandleFunc("GET /api/v1/pools/{name}/status", func(w http.ResponseWriter, r *http.Request) {
		out, err := zfs.Status(r.PathValue("name"))
		if err != nil {
			jsonError(w, err, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(out + "\n"))
	})

	destructiveTools := map[string]bool{
		"replace": true, "attach": true, "detach": true, "add": true, "remove": true,
		"export": true, "offline": true,
	}
	runTool := func(w http.ResponseWriter, r *http.Request, name string, v values, isJSON bool) {
		action := strings.ToLower(v.Get("action"))
		if token := requestToken(v, r); token != "" {
			if err := guard.executeExpected(w, r, v, token, "pool_tool", name, isJSON); err != nil {
				apiFail(w, r, isJSON, "/storage", err)
			}
			return
		}
		if destructiveTools[action] {
			apiFail(w, r, isJSON, "/storage",
				i18n.Errorf("%w : action %s via /api/v1/storage/preview", errConfirmationRequired, action))
			return
		}
		out, err := zfs.Tool(name, action, v.Get("device"), v.Get("new_device"), false)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", i18n.Errorf("%s: %w", out, err))
			return
		}
		apiWrite(w, r, isJSON, "/storage", map[string]any{"output": out})
	}
	mux.HandleFunc("POST /api/v1/pools/{name}/tools", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		runTool(w, r, r.PathValue("name"), v, isJSON)
	})
	mux.HandleFunc("POST /api/v1/pools/tools", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		runTool(w, r, v.Get("pool"), v, isJSON)
	})

	// Datasets : création réelle ZFS + déclaration dans config.json.
	mux.HandleFunc("POST /api/v1/pools/{name}/datasets", apiMutate(cfgPath, "/storage", func(v values, c *config.Config, r *http.Request) error {
		pool := r.PathValue("name")
		name := strings.TrimSpace(v.Get("name"))
		if name != "" && !strings.Contains(name, "/") {
			name = pool + "/" + name
		}
		if !datasetNameRE.MatchString(name) {
			return i18n.Errorf("nom de dataset invalide: %q", name)
		}
		mp := strings.TrimSpace(v.Get("mountpoint"))
		if mp == "" {
			mp = "/mnt/" + name
		}
		if !strings.HasPrefix(mp, "/mnt/") || strings.Contains(mp, "..") {
			return i18n.Errorf("mountpoint invalide: %q (attendu /mnt/...)", mp)
		}
		compression := strings.TrimSpace(v.Get("compression"))
		if compression == "" {
			compression = "lz4"
		}
		if !validCompression(compression) {
			return i18n.Errorf("compression invalide: %q", compression)
		}
		quota := strings.TrimSpace(v.Get("quota"))
		if quota != "" && !validSize(quota) {
			return i18n.Errorf("quota invalide: %q (ex. 100G)", quota)
		}
		if err := zfs.CreateDataset(name, mp, compression, quota, v.Bool("readonly")); err != nil {
			return err
		}
		if err := addDataset(c, pool, name, mp); err != nil {
			return err
		}
		if v.Has("snapshot_enabled") || v.Has("snapshot_every_hours") || v.Has("snapshot_keep") {
			return setDatasetSnapshotPolicy(c, name, parseSnapshotPolicy(v))
		}
		return nil
	}))
	mux.HandleFunc("DELETE /api/v1/pools/{name}/datasets/{dataset...}", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := guard.executeExpected(w, r, v, requestToken(v, r), "dataset_delete", r.PathValue("dataset"), isJSON || r.Method == http.MethodDelete); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
		}
	})
	mux.HandleFunc("POST /api/v1/pools/{name}/datasets/{dataset...}", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if v.Get("_method") != "DELETE" {
			apiFail(w, r, isJSON, "/storage", i18n.Errorf("utiliser _method=DELETE depuis un formulaire"))
			return
		}
		if err := guard.executeExpected(w, r, v, requestToken(v, r), "dataset_delete", r.PathValue("dataset"), isJSON); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
		}
	})
	setDataset := func(w http.ResponseWriter, r *http.Request, name string, v values, isJSON bool) {
		property := strings.TrimSpace(v.Get("property"))
		value := strings.TrimSpace(v.Get("value"))
		if err := validateProperty(property, value); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := zfs.SetDataset(name, property, value); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		apiWrite(w, r, isJSON, "/storage", map[string]any{"updated": name})
	}
	mux.HandleFunc("PUT /api/v1/datasets/{dataset...}", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		setDataset(w, r, r.PathValue("dataset"), v, isJSON)
	})
	mux.HandleFunc("POST /api/v1/datasets/update", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		setDataset(w, r, v.Get("dataset"), v, isJSON)
	})
	// Politique de snapshots automatiques (nasctl snapshots-auto).
	snapshotPolicy := func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := setDatasetSnapshotPolicy(c, v.Get("dataset"), parseSnapshotPolicy(v)); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		apiWrite(w, r, isJSON, "/storage", map[string]any{"dataset": v.Get("dataset"), "snapshot": "updated"})
	}
	mux.HandleFunc("PUT /api/v1/datasets/snapshot", snapshotPolicy)
	mux.HandleFunc("POST /api/v1/datasets/snapshot", snapshotPolicy)

	// Volumes (zvol).
	createVolume := func(w http.ResponseWriter, r *http.Request, pool string, v values, isJSON bool) {
		name := strings.TrimSpace(v.Get("name"))
		if name != "" && !strings.Contains(name, "/") {
			name = pool + "/" + name
		}
		if !strings.HasPrefix(name, pool+"/") || !datasetNameRE.MatchString(name) {
			apiFail(w, r, isJSON, "/storage", i18n.Errorf("nom de volume invalide: %q (attendu %s/...)", name, pool))
			return
		}
		size := strings.TrimSpace(v.Get("size"))
		if size == "none" || !validSize(size) {
			apiFail(w, r, isJSON, "/storage", i18n.Errorf("taille de volume invalide: %q (ex. 100G)", size))
			return
		}
		blocksize := strings.TrimSpace(v.Get("blocksize"))
		if blocksize != "" && !blocksizeRE.MatchString(blocksize) {
			apiFail(w, r, isJSON, "/storage", i18n.Errorf("blocksize invalide: %q (ex. 16K)", blocksize))
			return
		}
		if err := zfs.CreateVolume(name, size, blocksize); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		apiWrite(w, r, isJSON, "/storage", map[string]any{"created": name})
	}
	mux.HandleFunc("POST /api/v1/pools/{name}/volumes", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		createVolume(w, r, r.PathValue("name"), v, isJSON)
	})
	// Alias formulaire : le pool est un champ, pas un segment de chemin.
	mux.HandleFunc("POST /api/v1/pools/volumes", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		createVolume(w, r, v.Get("pool"), v, isJSON)
	})
	mux.HandleFunc("POST /api/v1/volumes/delete", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := guard.executeExpected(w, r, v, requestToken(v, r), "volume_delete", v.Get("name"), isJSON); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
		}
	})

	// Snapshots.
	mux.HandleFunc("POST /api/v1/snapshots", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if !snapshotNameRE.MatchString(v.Get("name")) {
			apiFail(w, r, isJSON, "/storage", i18n.Errorf("nom de snapshot invalide: %q", v.Get("name")))
			return
		}
		if err := zfs.CreateSnapshot(v.Get("path"), v.Get("name"), v.Bool("recursive")); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		apiWrite(w, r, isJSON, "/storage", map[string]any{"created": v.Get("path") + "@" + v.Get("name")})
	})
	mux.HandleFunc("POST /api/v1/snapshots/delete", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := guard.executeExpected(w, r, v, requestToken(v, r), "snapshot_delete", v.Get("name"), isJSON); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
		}
	})
	mux.HandleFunc("POST /api/v1/snapshots/rollback", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		if err := guard.executeExpected(w, r, v, requestToken(v, r), "snapshot_rollback", v.Get("name"), isJSON); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
		}
	})
	mux.HandleFunc("POST /api/v1/snapshots/clone", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		snapshot := v.Get("snapshot")
		target := strings.TrimSpace(v.Get("target"))
		if target != "" && !strings.Contains(target, "/") {
			if i := strings.Index(snapshot, "/"); i > 0 {
				target = snapshot[:i] + "/" + target
			}
		}
		if !datasetNameRE.MatchString(target) {
			apiFail(w, r, isJSON, "/storage", i18n.Errorf("cible de clone invalide: %q", target))
			return
		}
		if err := zfs.CloneSnapshot(snapshot, target); err != nil {
			apiFail(w, r, isJSON, "/storage", err)
			return
		}
		apiWrite(w, r, isJSON, "/storage", map[string]any{"cloned": target})
	})
}

func importPool(c *config.Config, name, newName string) error {
	ds, err := zfs.Import(name, newName, false)
	if err != nil {
		return err
	}
	final := name
	if newName != "" {
		final = newName
	}
	if poolIndex(c, final) >= 0 {
		return nil
	}
	pool := config.Pool{Name: final, Mountpoint: "/mnt/" + final}
	for _, d := range ds {
		if d.Name == final {
			continue
		}
		mp := d.Mountpoint
		if mp == "" || !strings.HasPrefix(mp, "/mnt/") {
			mp = "/mnt/" + d.Name
		}
		pool.Datasets = append(pool.Datasets, config.Dataset{Name: d.Name, Mountpoint: mp})
	}
	c.Storage.Pools = append(c.Storage.Pools, pool)
	if c.Storage.Pool == "" {
		c.Storage.Pool = final
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// parseSnapshotPolicy lit les champs snapshot_* d'un formulaire ou d'un JSON
// (dataset déjà créé : PUT /datasets/snapshot).
func parseSnapshotPolicy(v values) config.SnapshotPolicy {
	p := config.SnapshotPolicy{
		Enabled: v.Bool("enabled") || v.Bool("snapshot_enabled"),
		Prefix:  strings.TrimSpace(v.Get("prefix")),
	}
	if p.Prefix == "" {
		p.Prefix = strings.TrimSpace(v.Get("snapshot_prefix"))
	}
	for _, f := range []struct {
		dst *int
		key string
	}{{&p.EveryHours, "every_hours"}, {&p.EveryHours, "snapshot_every_hours"}, {&p.Keep, "keep"}, {&p.Keep, "snapshot_keep"}} {
		if s := strings.TrimSpace(v.Get(f.key)); s != "" {
			if n, err := strconv.Atoi(s); err == nil {
				*f.dst = n
			}
		}
	}
	return p
}

func setDatasetSnapshotPolicy(c *config.Config, name string, p config.SnapshotPolicy) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return i18n.Errorf("dataset requis")
	}
	for i := range c.Storage.Pools {
		for j := range c.Storage.Pools[i].Datasets {
			if c.Storage.Pools[i].Datasets[j].Name == name {
				c.Storage.Pools[i].Datasets[j].Snapshot = p
				return nil
			}
		}
	}
	return i18n.Errorf("dataset non déclaré dans storage.pools: %s", name)
}
