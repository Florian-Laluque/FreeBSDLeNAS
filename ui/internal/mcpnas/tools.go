package mcpnas

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func boolPtr(v bool) *bool { return &v }

func addTool[In any](s *mcp.Server, tool *mcp.Tool, fn func(context.Context, In) (any, error)) {
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		out, err := fn(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		return nil, out, nil
	})
}

func readTool(name, description string) *mcp.Tool {
	return &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)},
	}
}

func writeTool(name, description string) *mcp.Tool {
	return &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)},
	}
}

func destructiveTool(name, description string) *mcp.Tool {
	return &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(true), OpenWorldHint: boolPtr(false)},
	}
}

type noInput struct{}

type nameInput struct {
	Name string `json:"name" jsonschema:"nom de la ressource"`
}

type poolNameInput struct {
	Pool string `json:"pool" jsonschema:"nom du pool ZFS"`
}

type jobInput struct {
	ID string `json:"id" jsonschema:"identifiant du job Bastille"`
}

type browseInput struct {
	Path string `json:"path" jsonschema:"chemin absolu sous /mnt"`
}

type datasetCreateInput struct {
	Pool       string `json:"pool" jsonschema:"nom du pool"`
	Name       string `json:"name" jsonschema:"nom du dataset (court ou complet)"`
	Mountpoint string `json:"mountpoint,omitempty" jsonschema:"point de montage optionnel"`
}

type snapshotCreateInput struct {
	Path      string `json:"path" jsonschema:"dataset ZFS (ex. zdata/data)"`
	Name      string `json:"name" jsonschema:"nom du snapshot"`
	Recursive bool   `json:"recursive,omitempty" jsonschema:"snapshot récursif"`
}

type smbShareCreateInput struct {
	Name          string `json:"name" jsonschema:"nom du partage"`
	Path          string `json:"path" jsonschema:"chemin sous /mnt ou dataset"`
	Comment       string `json:"comment,omitempty"`
	Readonly      bool   `json:"readonly,omitempty"`
	GuestOK       bool   `json:"guest_ok,omitempty"`
	ValidUsers    string `json:"valid_users,omitempty" jsonschema:"utilisateurs séparés par des virgules"`
	HostsAllow    string `json:"hosts_allow,omitempty"`
	CreateMask    string `json:"create_mask,omitempty"`
	DirectoryMask string `json:"directory_mask,omitempty"`
	ZFSACL        bool   `json:"zfs_acl,omitempty"`
	Recycle       bool   `json:"recycle,omitempty"`
	Apple         bool   `json:"apple,omitempty"`
	TimeMachine   bool   `json:"time_machine,omitempty"`
	Extra         string `json:"extra,omitempty" jsonschema:"options Samba supplémentaires, une par ligne"`
}

type nfsExportCreateInput struct {
	Path    string `json:"path" jsonschema:"chemin sous /mnt"`
	Clients string `json:"clients,omitempty" jsonschema:"clients NFS, ex. 192.168.1.0/24"`
	Options string `json:"options,omitempty" jsonschema:"options NFS, ex. rw"`
}

type accountCreateInput struct {
	Name string `json:"name" jsonschema:"nom du compte (minuscules)"`
	UID  int    `json:"uid" jsonschema:"UID explicite"`
	GID  int    `json:"gid" jsonschema:"GID principal ou SFTP"`
	Home string `json:"home" jsonschema:"home sous /mnt"`
	SFTP bool   `json:"sftp,omitempty"`
	SMB  bool   `json:"smb,omitempty"`
}

type accountPasswordInput struct {
	Name     string `json:"name"`
	Password string `json:"password" jsonschema:"nouveau mot de passe (8 caractères minimum)"`
	Confirm  string `json:"confirm" jsonschema:"confirmation du mot de passe"`
}

type jailCreateInput struct {
	Name      string `json:"name"`
	Release   string `json:"release,omitempty" jsonschema:"release FreeBSD, ex. 15.2-RELEASE"`
	IP        string `json:"ip" jsonschema:"adresse IPv4 de la jail"`
	Interface string `json:"interface,omitempty" jsonschema:"interface hôte, ex. vtnet0"`
	VNET      bool   `json:"vnet,omitempty"`
	Autostart bool   `json:"autostart,omitempty"`
	Start     bool   `json:"start,omitempty"`
}

type jailActionInput struct {
	Name   string `json:"name"`
	Action string `json:"action" jsonschema:"start, stop ou restart"`
}

type templateApplyInput struct {
	Target   string `json:"target" jsonschema:"jail cible"`
	Template string `json:"template" jsonschema:"template, ex. www/garage"`
	Source   string `json:"source,omitempty" jsonschema:"catalog ou git"`
	GitURL   string `json:"git_url,omitempty"`
	Subpath  string `json:"subpath,omitempty"`
	Args     string `json:"args,omitempty" jsonschema:"arguments CLE=valeur, une par ligne"`
	Confirm  bool   `json:"confirm" jsonschema:"confirmation obligatoire : le template exécute des commandes root"`
}

type networkSaveInput struct {
	Interface   string   `json:"interface,omitempty"`
	IPv4Mode    string   `json:"ipv4_mode,omitempty" jsonschema:"dhcp, static ou none"`
	IPv4        string   `json:"ipv4,omitempty"`
	Gateway     string   `json:"gateway,omitempty"`
	IPv6Mode    string   `json:"ipv6_mode,omitempty" jsonschema:"off, slaac ou static"`
	IPv6        string   `json:"ipv6,omitempty"`
	IPv6Gateway string   `json:"ipv6_gateway,omitempty"`
	DNS         []string `json:"dns,omitempty"`
	PFExtra     string   `json:"pf_extra,omitempty" jsonschema:"règles pf supplémentaires, une par ligne"`
}

type storagePreviewInput struct {
	Kind       string   `json:"kind" jsonschema:"pool_create, pool_tool, dataset_delete, volume_delete, snapshot_delete, snapshot_rollback ou pool_import_force"`
	Name       string   `json:"name,omitempty" jsonschema:"cible principale"`
	Pool       string   `json:"pool,omitempty"`
	Mountpoint string   `json:"mountpoint,omitempty"`
	Action     string   `json:"action,omitempty" jsonschema:"pour pool_tool : scrub, offline, online, clear, history, replace, attach, detach, add"`
	Device     string   `json:"device,omitempty"`
	NewDevice  string   `json:"new_device,omitempty"`
	NewName    string   `json:"new_name,omitempty"`
	VdevType   string   `json:"vdev_type,omitempty" jsonschema:"stripe, mirror, raidz1, raidz2 ou raidz3"`
	Disks      []string `json:"disks,omitempty"`
}

type storageExecuteInput struct {
	Token        string `json:"token" jsonschema:"jeton retourné par nas_storage_preview"`
	Confirmation string `json:"confirmation" jsonschema:"nom exact de la cible"`
	Confirm      bool   `json:"confirm" jsonschema:"doit être true après approbation humaine"`
}

// Register enregistre les outils. En mode read-only, aucun outil mutant n'est
// exposé.
func Register(s *mcp.Server, c *Client, readOnly bool) {
	registerReadTools(s, c)
	if readOnly {
		return
	}
	registerWriteTools(s, c)
	registerDestructiveTools(s, c)
}

func registerReadTools(s *mcp.Server, c *Client) {
	addTool(s, readTool("nas_status", "État système, réseau, pools et services."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/status")
	})
	addTool(s, readTool("nas_dashboard", "Informations détaillées : CPU, mémoire, uptime, pools."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/dashboard")
	})
	addTool(s, readTool("nas_disks", "Disques détectés par GEOM avec label GPT, taille et type."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/disks")
	})
	addTool(s, readTool("nas_pools", "Pools ZFS et datasets déclarés."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/pools")
	})
	addTool(s, readTool("nas_pool_info", "Pools, datasets, snapshots et volumes ZFS."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/pools/info")
	})
	addTool(s, readTool("nas_pool_status", "Sortie de zpool status pour un pool."), func(ctx context.Context, in poolNameInput) (any, error) {
		if in.Pool == "" {
			return nil, fmt.Errorf("pool requis")
		}
		return c.Get(ctx, "/pools/"+escape(in.Pool)+"/status")
	})
	addTool(s, readTool("nas_network", "Configuration IPv4/IPv6/DNS et règles pf supplémentaires."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/network")
	})
	addTool(s, readTool("nas_shares_smb", "Partages SMB configurés."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/shares/smb")
	})
	addTool(s, readTool("nas_shares_nfs", "Exports NFS configurés."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/shares/nfs")
	})
	addTool(s, readTool("nas_accounts", "Groupes et comptes déclarés (hashes masqués)."), func(ctx context.Context, _ noInput) (any, error) {
		return redactedGet(ctx, c, "/accounts")
	})
	addTool(s, readTool("nas_bastille_jails", "Jails Bastille et leur état."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/bastille/jails")
	})
	addTool(s, readTool("nas_bastille_templates", "Catalogue de templates, templates installés et jails."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Get(ctx, "/bastille/templates")
	})
	addTool(s, readTool("nas_job", "État et sortie d'un job Bastille (secrets masqués)."), func(ctx context.Context, in jobInput) (any, error) {
		if in.ID == "" {
			return nil, fmt.Errorf("id requis")
		}
		out, err := c.Get(ctx, "/bastille/jobs/"+escape(in.ID))
		if err != nil {
			return nil, err
		}
		return redactJob(out), nil
	})
	addTool(s, readTool("nas_browse", "Liste les sous-répertoires sous /mnt."), func(ctx context.Context, in browseInput) (any, error) {
		return c.Get(ctx, query("/files/browse", url.Values{"path": {in.Path}}))
	})
	addTool(s, readTool("nas_config", "Configuration courante (hashes et secrets masqués)."), func(ctx context.Context, _ noInput) (any, error) {
		return redactedGet(ctx, c, "/config")
	})
}

func registerWriteTools(s *mcp.Server, c *Client) {
	addTool(s, writeTool("nas_dataset_create", "Crée un dataset ZFS et le déclare dans la configuration."), func(ctx context.Context, in datasetCreateInput) (any, error) {
		if in.Pool == "" || in.Name == "" {
			return nil, fmt.Errorf("pool et name requis")
		}
		body := map[string]any{"name": in.Name}
		if in.Mountpoint != "" {
			body["mountpoint"] = in.Mountpoint
		}
		return c.Post(ctx, "/pools/"+escape(in.Pool)+"/datasets", body)
	})
	addTool(s, writeTool("nas_snapshot_create", "Crée un snapshot ZFS."), func(ctx context.Context, in snapshotCreateInput) (any, error) {
		if in.Path == "" || in.Name == "" {
			return nil, fmt.Errorf("path et name requis")
		}
		return c.Post(ctx, "/snapshots", map[string]any{
			"path": in.Path, "name": in.Name, "recursive": in.Recursive,
		})
	})
	addTool(s, writeTool("nas_smb_share_create", "Crée un partage SMB et redémarre Samba."), func(ctx context.Context, in smbShareCreateInput) (any, error) {
		if in.Name == "" || in.Path == "" {
			return nil, fmt.Errorf("name et path requis")
		}
		body := map[string]any{
			"name": in.Name, "path": in.Path, "comment": in.Comment,
			"readonly": in.Readonly, "guest_ok": in.GuestOK, "valid_users": in.ValidUsers,
			"hosts_allow": in.HostsAllow, "create_mask": in.CreateMask,
			"directory_mask": in.DirectoryMask, "zfs_acl": in.ZFSACL,
			"recycle": in.Recycle, "apple": in.Apple, "time_machine": in.TimeMachine,
			"extra": in.Extra,
		}
		return c.Post(ctx, "/shares/smb", body)
	})
	addTool(s, writeTool("nas_nfs_export_create", "Crée un export NFS."), func(ctx context.Context, in nfsExportCreateInput) (any, error) {
		if in.Path == "" {
			return nil, fmt.Errorf("path requis")
		}
		return c.Post(ctx, "/shares/nfs", map[string]any{
			"path": in.Path, "clients": in.Clients, "options": in.Options,
		})
	})
	addTool(s, writeTool("nas_account_create", "Crée un compte système (SFTP/SMB) et l'applique."), func(ctx context.Context, in accountCreateInput) (any, error) {
		if in.Name == "" || in.UID <= 0 || in.GID <= 0 || in.Home == "" {
			return nil, fmt.Errorf("name, uid, gid et home requis")
		}
		return c.Post(ctx, "/accounts/users", map[string]any{
			"name": in.Name, "uid": in.UID, "gid": in.GID, "home": in.Home,
			"sftp": in.SFTP, "smb": in.SMB,
		})
	})
	addTool(s, writeTool("nas_account_password", "Définit le mot de passe système et SMB d'un compte."), func(ctx context.Context, in accountPasswordInput) (any, error) {
		if in.Name == "" || len(in.Password) < 8 {
			return nil, fmt.Errorf("name et mot de passe (8 caractères minimum) requis")
		}
		if in.Password != in.Confirm {
			return nil, fmt.Errorf("les mots de passe ne correspondent pas")
		}
		return c.Post(ctx, "/accounts/users/"+escape(in.Name)+"/password", map[string]any{
			"password": in.Password, "confirm": in.Confirm,
		})
	})
	addTool(s, writeTool("nas_jail_create", "Crée une jail Bastille (sans template). Utiliser ensuite nas_template_apply avec confirm=true."), func(ctx context.Context, in jailCreateInput) (any, error) {
		if in.Name == "" || in.IP == "" || in.Release == "" {
			return nil, fmt.Errorf("name, ip et release requis")
		}
		return c.Post(ctx, "/bastille/jails", map[string]any{
			"name": in.Name, "release": in.Release, "ip": in.IP,
			"interface": in.Interface, "vnet": in.VNET,
			"autostart": in.Autostart, "start": in.Start,
		})
	})
	addTool(s, writeTool("nas_jail_action", "Démarre, arrête ou redémarre une jail."), func(ctx context.Context, in jailActionInput) (any, error) {
		action := strings.ToLower(strings.TrimSpace(in.Action))
		switch action {
		case "start", "stop", "restart":
		default:
			return nil, fmt.Errorf("action invalide: %s (start, stop ou restart)", in.Action)
		}
		if in.Name == "" {
			return nil, fmt.Errorf("name requis")
		}
		return c.Post(ctx, "/bastille/jails/"+escape(in.Name)+"/"+action, nil)
	})
	addTool(s, destructiveTool("nas_template_apply", "Applique un template Bastille (job). Exige confirm=true."), func(ctx context.Context, in templateApplyInput) (any, error) {
		if in.Target == "" || in.Template == "" {
			return nil, fmt.Errorf("target et template requis")
		}
		if !in.Confirm {
			return nil, fmt.Errorf("confirm=true obligatoire : un template exécute des commandes root")
		}
		body := map[string]any{
			"target": in.Target, "template": in.Template,
			"source": in.Source, "git_url": in.GitURL,
			"subpath": in.Subpath, "args": in.Args, "confirm": true,
		}
		return c.Post(ctx, "/bastille/templates/apply", body)
	})
	addTool(s, writeTool("nas_network_save", "Enregistre la configuration réseau (sans l'appliquer). Les champs vides conservent la valeur actuelle."), func(ctx context.Context, in networkSaveInput) (any, error) {
		cur, err := c.Get(ctx, "/network")
		if err != nil {
			return nil, err
		}
		body, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("réponse /network inattendue")
		}
		set := func(key, value string) {
			if strings.TrimSpace(value) != "" {
				body[key] = value
			}
		}
		set("interface", in.Interface)
		set("ipv4_mode", in.IPv4Mode)
		set("ipv4", in.IPv4)
		set("gateway", in.Gateway)
		set("ipv6_mode", in.IPv6Mode)
		set("ipv6", in.IPv6)
		set("ipv6_gateway", in.IPv6Gateway)
		set("pf_extra", in.PFExtra)
		if in.DNS != nil {
			body["dns"] = strings.Join(in.DNS, ",")
		} else if raw, ok := body["dns"].([]any); ok {
			parts := make([]string, 0, len(raw))
			for _, v := range raw {
				parts = append(parts, fmt.Sprint(v))
			}
			body["dns"] = strings.Join(parts, ",")
		}
		return c.Put(ctx, "/network", body)
	})
	addTool(s, writeTool("nas_network_apply", "Applique immédiatement le réseau et recharge pf ; peut couper l'accès si l'IP change."), func(ctx context.Context, _ noInput) (any, error) {
		return c.Post(ctx, "/network/apply", map[string]any{})
	})
}

func registerDestructiveTools(s *mcp.Server, c *Client) {
	addTool(s, writeTool("nas_storage_preview", "Prépare une action destructive et retourne commande, cible, jeton et confirmation attendue."), func(ctx context.Context, in storagePreviewInput) (any, error) {
		if in.Kind == "" {
			return nil, fmt.Errorf("kind requis")
		}
		body := map[string]any{"kind": in.Kind}
		if in.Name != "" {
			body["name"] = in.Name
		}
		if in.Pool != "" {
			body["pool"] = in.Pool
		}
		if in.Mountpoint != "" {
			body["mountpoint"] = in.Mountpoint
		}
		if in.Action != "" {
			body["action"] = in.Action
		}
		if in.Device != "" {
			body["device"] = in.Device
		}
		if in.NewDevice != "" {
			body["new_device"] = in.NewDevice
		}
		if in.NewName != "" {
			body["new_name"] = in.NewName
		}
		if len(in.Disks) > 0 {
			vdevType := in.VdevType
			if vdevType == "" {
				vdevType = "stripe"
			}
			body["vdevs"] = []map[string]any{{"type": vdevType, "disks": in.Disks}}
		}
		return c.Post(ctx, "/storage/preview", body)
	})
	addTool(s, destructiveTool("nas_storage_execute", "Exécute une action destructive préparée. Exige token, cible exacte et confirm=true."), func(ctx context.Context, in storageExecuteInput) (any, error) {
		if in.Token == "" || in.Confirmation == "" || !in.Confirm {
			return nil, fmt.Errorf("token, confirmation exacte et confirm=true requis")
		}
		return c.Post(ctx, "/storage/execute", map[string]any{
			"token": in.Token, "confirmation": in.Confirmation, "confirm": true,
		})
	})
}

func redactedGet(ctx context.Context, c *Client, path string) (any, error) {
	out, err := c.Get(ctx, path)
	if err != nil {
		return nil, err
	}
	return redactSecrets(out), nil
}

func redactJob(v any) any {
	v = redactSecrets(v)
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if s, ok := m["output"].(string); ok {
		m["output"] = scrubSecretLines(s)
	}
	return m
}

func scrubSecretLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		low := strings.ToLower(line)
		for _, needle := range []string{"secret key", "secret_key", "rpc_secret", "admin_token", "metrics_token", "password"} {
			if strings.Contains(low, needle) {
				lines[i] = redacted
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}
