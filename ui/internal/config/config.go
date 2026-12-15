// Package config — schéma de config.json et lecture via encoding/json.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"regexp"
	"strings"
)

const (
	DefaultPath          = "/conf/config.json"
	CurrentSchemaVersion = 1
)

type Config struct {
	SchemaVersion int      `json:"schema_version"`
	System        System   `json:"system"`
	Network       Network  `json:"network"`
	Storage       Storage  `json:"storage"`
	Services      Services `json:"services"`
	Accounts      Accounts `json:"accounts"`
	Jails         Jails    `json:"jails"`
	VMs           VMs      `json:"vms,omitempty"`
}

type System struct {
	Hostname          string      `json:"hostname"`
	Domain            string      `json:"domain"`
	Timezone          string      `json:"timezone"`
	AdminPasswordHash string      `json:"admin_password_hash"`
	Cron              []CronJob   `json:"cron,omitempty"`
	Smart             SmartConfig `json:"smart,omitempty"`
}

// SmartConfig pilote le contrôle SMART périodique (nasctl smart-check).
type SmartConfig struct {
	Enabled      bool   `json:"enabled"`
	EveryHours   int    `json:"every_hours,omitempty"`
	WarningTemp  int    `json:"warning_temp,omitempty"`
	CriticalTemp int    `json:"critical_temp,omitempty"`
	Webhook      string `json:"webhook,omitempty"`
	// Smartd active la surveillance continue smartd(8) (auto-tests, attributs)
	// en plus du contrôle périodique nasctl smart-check.
	Smartd   bool   `json:"smartd,omitempty"`
	SelfTest string `json:"self_test,omitempty"`
}

func (s SmartConfig) EffectiveSelfTest() string {
	if s.SelfTest == "" {
		return "S/../.././02|L/../../6/03"
	}
	return s.SelfTest
}

func (s SmartConfig) EffectiveEveryHours() int {
	if s.EveryHours <= 0 {
		return 6
	}
	return s.EveryHours
}

func (s SmartConfig) EffectiveWarningTemp() int {
	if s.WarningTemp <= 0 {
		return 50
	}
	return s.WarningTemp
}

func (s SmartConfig) EffectiveCriticalTemp() int {
	if s.CriticalTemp <= 0 {
		return 60
	}
	return s.CriticalTemp
}

// CronJob est une entrée de /etc/cron.d/nas générée par apply-config.
type CronJob struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
	User     string `json:"user,omitempty"`
	Enabled  bool   `json:"enabled"`
}

type Network struct {
	Interface   string   `json:"interface"`
	IPv4Mode    string   `json:"ipv4_mode,omitempty"` // dhcp | static | none
	IPv4        string   `json:"ipv4"`
	Gateway     string   `json:"gateway,omitempty"`
	IPv6Mode    string   `json:"ipv6_mode,omitempty"` // off | slaac | static
	IPv6        string   `json:"ipv6,omitempty"`
	IPv6Gateway string   `json:"ipv6_gateway,omitempty"`
	DNS         []string `json:"dns"`
	// PFExtra contient des règles pf supplémentaires, une par ligne. Utile
	// pour exposer un service de jail (ex. port 3900 de Garage) derrière le
	// pf « block in all » généré par l'appliance.
	PFExtra string `json:"pf_extra,omitempty"`
}

func (n Network) EffectiveIPv4Mode() string {
	if n.IPv4Mode != "" {
		return n.IPv4Mode
	}
	if n.IPv4 == "" || strings.EqualFold(n.IPv4, "dhcp") {
		return "dhcp"
	}
	return "static"
}

func (n Network) EffectiveIPv6Mode() string {
	if n.IPv6Mode != "" {
		return n.IPv6Mode
	}
	if n.IPv6 != "" {
		return "static"
	}
	return "off"
}

type Storage struct {
	// Pool est conservé pour les anciennes configs mono-pool.
	Pool           string `json:"pool"`
	Pools          []Pool `json:"pools"`
	JailsDataset   string `json:"jails_dataset"`
	DataDataset    string `json:"data_dataset"`
	ISCSIDataset   string `json:"iscsi_dataset"`
	LogDataset     string `json:"log_dataset"`
	ZpoolCachefile string `json:"zpool_cachefile"`
}

// Pool décrit un pool de données et les datasets à monter au boot.
type Pool struct {
	Name       string    `json:"name"`
	Mountpoint string    `json:"mountpoint"`
	Vdevs      []Vdev    `json:"vdevs"`
	Datasets   []Dataset `json:"datasets"`
}

// Vdev décrit un élément top-level d'un pool (disque, mirror, raidz...).
type Vdev struct {
	Type  string   `json:"type"`
	Disks []string `json:"disks"`
}

type Dataset struct {
	Name       string `json:"name"`
	Mountpoint string `json:"mountpoint"`
	// Snapshot pilote les snapshots automatiques (nasctl snapshots-auto).
	Snapshot SnapshotPolicy `json:"snapshot,omitempty"`
}

// SnapshotPolicy décrit la création et la rotation de snapshots ZFS
// automatiques pour un dataset. EveryHours=24 pour du quotidien, 168 pour de
// l'hebdomadaire.
type SnapshotPolicy struct {
	Enabled    bool   `json:"enabled"`
	EveryHours int    `json:"every_hours,omitempty"`
	Keep       int    `json:"keep,omitempty"`
	Prefix     string `json:"prefix,omitempty"`
}

func (p SnapshotPolicy) EffectivePrefix() string {
	if p.Prefix == "" {
		return "auto"
	}
	return p.Prefix
}

func (p SnapshotPolicy) EffectiveEveryHours() int {
	if p.EveryHours <= 0 {
		return 24
	}
	return p.EveryHours
}

func (p SnapshotPolicy) EffectiveKeep() int {
	if p.Keep <= 0 {
		return 30
	}
	return p.Keep
}

// HasPools indique si au moins un pool est déclaré (ancien ou nouveau schéma).
func (s Storage) HasPools() bool { return s.Pool != "" || len(s.Pools) > 0 }

type Services struct {
	SSH   SSH   `json:"ssh"`
	NFS   NFS   `json:"nfs"`
	SMB   SMB   `json:"smb"`
	ISCSI ISCSI `json:"iscsi"`
	UI    UI    `json:"ui"`
}

type SSH struct {
	Enable   bool   `json:"enable"`
	SFTP     bool   `json:"sftp"`
	SFTPRoot string `json:"sftp_root"`
}

type NFS struct {
	Enable  bool        `json:"enable"`
	Version int         `json:"version"`
	Exports []NFSExport `json:"exports"`
}

type NFSExport struct {
	Path    string `json:"path"`
	Clients string `json:"clients"`
	Options string `json:"options"`
}

// HostPath renvoie le chemin monté sur l'hôte, comme hostPath() de nasctl.
func (e NFSExport) HostPath() string {
	if strings.HasPrefix(e.Path, "/") {
		return e.Path
	}
	return "/mnt/" + e.Path
}

// SMB reflète les réglages globaux du serveur Samba (SMB/CIFS).
type SMB struct {
	Enable          bool      `json:"enable"`
	Workgroup       string    `json:"workgroup"`
	NetBIOSName     string    `json:"netbios_name,omitempty"`
	ServerString    string    `json:"server_string,omitempty"`
	LocalMaster     bool      `json:"local_master,omitempty"`
	DomainMaster    bool      `json:"domain_master,omitempty"`
	PreferredMaster bool      `json:"preferred_master,omitempty"`
	TimeServer      bool      `json:"time_server,omitempty"`
	WINSSupport     bool      `json:"wins_support,omitempty"`
	WINSServer      string    `json:"wins_server,omitempty"`
	Interfaces      []string  `json:"interfaces,omitempty"`
	BindInterfaces  bool      `json:"bind_interfaces_only,omitempty"`
	MinProtocol     string    `json:"min_protocol,omitempty"`
	MaxProtocol     string    `json:"max_protocol,omitempty"`
	UnixCharset     string    `json:"unix_charset,omitempty"`
	DOSCharset      string    `json:"dos_charset,omitempty"`
	LogLevel        int       `json:"log_level,omitempty"`
	MapToGuest      string    `json:"map_to_guest,omitempty"`
	GuestAccount    string    `json:"guest_account,omitempty"`
	NullPasswords   bool      `json:"null_passwords,omitempty"`
	UnixExtensions  *bool     `json:"unix_extensions,omitempty"`
	EASupport       bool      `json:"ea_support,omitempty"`
	StoreDOSAttrs   bool      `json:"store_dos_attributes,omitempty"`
	HostsAllow      string    `json:"hosts_allow,omitempty"`
	HostsDeny       string    `json:"hosts_deny,omitempty"`
	Extra           string    `json:"extra,omitempty"`
	Shares          []SMShare `json:"shares"`
}

// SMShare décrit un partage SMB avec les options courantes de XigmaNAS/Samba.
// Les pointeurs Browseable/Available distinguent « non renseigné » (défaut
// yes) de « explicitement non ».
type SMShare struct {
	Name               string `json:"name"`
	Comment            string `json:"comment,omitempty"`
	Path               string `json:"path"`
	Browseable         *bool  `json:"browseable,omitempty"`
	Available          *bool  `json:"available,omitempty"`
	Readonly           bool   `json:"readonly"`
	GuestOK            bool   `json:"guest_ok,omitempty"`
	GuestOnly          bool   `json:"guest_only,omitempty"`
	AccessBased        bool   `json:"access_based_share_enum,omitempty"`
	ValidUsers         string `json:"valid_users,omitempty"`
	InvalidUsers       string `json:"invalid_users,omitempty"`
	ReadList           string `json:"read_list,omitempty"`
	WriteList          string `json:"write_list,omitempty"`
	AdminUsers         string `json:"admin_users,omitempty"`
	HostsAllow         string `json:"hosts_allow,omitempty"`
	HostsDeny          string `json:"hosts_deny,omitempty"`
	MaxConnections     int    `json:"max_connections,omitempty"`
	ForceUser          string `json:"force_user,omitempty"`
	ForceGroup         string `json:"force_group,omitempty"`
	CreateMask         string `json:"create_mask,omitempty"`
	DirectoryMask      string `json:"directory_mask,omitempty"`
	InheritPermissions bool   `json:"inherit_permissions,omitempty"`
	InheritACLs        bool   `json:"inherit_acls,omitempty"`
	InheritOwner       bool   `json:"inherit_owner,omitempty"`
	ZFSACL             bool   `json:"zfs_acl,omitempty"`
	ShowDotFiles       bool   `json:"show_dot_files,omitempty"`
	HideFiles          string `json:"hide_files,omitempty"`
	VetoFiles          string `json:"veto_files,omitempty"`
	DeleteVetoFiles    bool   `json:"delete_veto_files,omitempty"`
	WideLinks          bool   `json:"wide_links,omitempty"`
	StoreDOSAttrs      bool   `json:"store_dos_attributes,omitempty"`
	Recycle            bool   `json:"recycle,omitempty"`
	RecycleRepository  string `json:"recycle_repository,omitempty"`
	RecycleKeepTree    bool   `json:"recycle_keep_tree,omitempty"`
	RecycleVersions    bool   `json:"recycle_versions,omitempty"`
	RecycleTouch       bool   `json:"recycle_touch,omitempty"`
	RecycleExclude     string `json:"recycle_exclude,omitempty"`
	Apple              bool   `json:"apple,omitempty"`
	TimeMachine        bool   `json:"time_machine,omitempty"`
	TimeMachineMaxSize string `json:"time_machine_max_size,omitempty"`
	FruitMetadata      string `json:"fruit_metadata,omitempty"`
	FruitResource      string `json:"fruit_resource,omitempty"`
	ShadowCopy         bool   `json:"shadow_copy,omitempty"`
	ShadowFormat       string `json:"shadow_format,omitempty"`
	Extra              string `json:"extra,omitempty"`
}

// IsBrowseable et IsAvailable appliquent le défaut Samba (yes).
func (s SMShare) IsBrowseable() bool {
	return s.Browseable == nil || *s.Browseable
}

func (s SMShare) IsAvailable() bool {
	return s.Available == nil || *s.Available
}

func (s SMB) UnixExtensionsEnabled() bool {
	return s.UnixExtensions == nil || *s.UnixExtensions
}

// HostPath renvoie le chemin monté sur l'hôte, comme hostPath() de nasctl.
func (s SMShare) HostPath() string {
	if strings.HasPrefix(s.Path, "/") {
		return s.Path
	}
	return "/mnt/" + s.Path
}

var (
	smbShareNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,79}$`)
	smbNetBIOSRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,14}$`)
	smbMaskRE      = regexp.MustCompile(`^0?[0-7]{3,4}$`)
	smbCharsetRE   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

func validateSMBExtra(extra string) error {
	for i, line := range strings.Split(extra, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.ContainsAny(line, "[]") {
			return fmt.Errorf("smb extra ligne %d: sections interdites", i+1)
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			return fmt.Errorf("smb extra ligne %d: format attendu « paramètre = valeur »", i+1)
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		if key == "include" || key == "config file" {
			return fmt.Errorf("smb extra ligne %d: %s interdit", i+1, key)
		}
	}
	return nil
}

type ISCSI struct {
	Enable  bool          `json:"enable"`
	Targets []ISCSITarget `json:"targets"`
}

type ISCSITarget struct {
	Name string `json:"name"`
	Zvol string `json:"zvol"`
}

type UI struct {
	Enable bool   `json:"enable"`
	Listen string `json:"listen"`
	Port   int    `json:"port"`
}

// Accounts définit les identités à UID/GID fixes partagées par SFTP, SMB et NFS.
type Accounts struct {
	Group     string        `json:"group"`
	GID       int           `json:"gid"`
	SFTPGroup string        `json:"sftp_group"`
	SFTPGID   int           `json:"sftp_gid"`
	Users     []AccountUser `json:"users"`
}

type AccountUser struct {
	Name string `json:"name"`
	UID  int    `json:"uid"`
	GID  int    `json:"gid"`
	Home string `json:"home"`
	SFTP bool   `json:"sftp"`
	SMB  bool   `json:"smb"`
	// PasswordHash est le hash crypt(3) du mot de passe système, jamais le
	// mot de passe en clair. Il permet de réappliquer le mot de passe au boot.
	PasswordHash string `json:"password_hash,omitempty"`
}

// Jails décrit Bastille. Tout l'état (config, releases, templates, jails,
// logs) vit sur le pool de données, jamais sur /conf ni dans le root RAM.
type Jails struct {
	Enable            bool        `json:"enable"`
	Dataset           string      `json:"dataset,omitempty"`
	Prefix            string      `json:"prefix,omitempty"`
	Release           string      `json:"release"`
	PkgbaseSet        string      `json:"pkgbase_set,omitempty"`
	BootstrapArchives string      `json:"bootstrap_archives,omitempty"`
	URL               string      `json:"url,omitempty"`
	Network           JailNetwork `json:"network"`
	Entries           []JailEntry `json:"entries"`
}

// JailNetwork reflète les réglages Bastille de réseau.
type JailNetwork struct {
	Mode      string `json:"mode,omitempty"` // loopback | shared | vnet
	Interface string `json:"interface,omitempty"`
	Gateway   string `json:"gateway,omitempty"`
	Gateway6  string `json:"gateway6,omitempty"`
	Shared    string `json:"shared,omitempty"`
	Loopback  string `json:"loopback,omitempty"`
	VnetType  string `json:"vnet_type,omitempty"`
	PFExtIf   string `json:"pf_ext_if,omitempty"`
	PFTable   string `json:"pf_table,omitempty"`
}

type JailEntry struct {
	Name      string      `json:"name"`
	Release   string      `json:"release,omitempty"`
	IP        string      `json:"ip,omitempty"`
	Interface string      `json:"interface,omitempty"`
	VNET      bool        `json:"vnet,omitempty"`
	Template  string      `json:"template,omitempty"`
	Autostart bool        `json:"autostart"`
	Tags      []string    `json:"tags,omitempty"`
	Priority  int         `json:"priority,omitempty"`
	Type      string      `json:"type,omitempty"` // thin (défaut) | thick
	Mounts    []JailMount `json:"mounts,omitempty"`
}

// JailMount monte un chemin de l'hôte dans une jail (nullfs), écrit dans le
// fstab de la jail par nasctl bastille-sync. Source sous /mnt, cible absolue.
// VMs décrit vm-bhyve. Comme Bastille, tout l'état (config, disques, ISO)
// vit sur un dataset du pool de données ; le root RAM n'a que le binaire.
type VMs struct {
	Enable    bool      `json:"enable"`
	Dataset   string    `json:"dataset,omitempty"`
	Switch    string    `json:"switch,omitempty"`    // switch vm-bhyve, défaut public
	Interface string    `json:"interface,omitempty"` // uplink du switch
	Entries   []VMEntry `json:"entries,omitempty"`
}

type VMEntry struct {
	Name      string `json:"name"`
	CPUs      int    `json:"cpus,omitempty"`
	Memory    string `json:"memory,omitempty"` // ex. 2G
	Disk      string `json:"disk,omitempty"`   // ex. 20G
	Loader    string `json:"loader,omitempty"` // uefi | bhyveload | grub
	Template  string `json:"template,omitempty"`
	Autostart bool   `json:"autostart,omitempty"`
}

func (v VMs) EffectiveSwitch() string {
	if v.Switch == "" {
		return "public"
	}
	return v.Switch
}

type JailMount struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

func (n JailNetwork) EffectiveMode() string {
	if n.Mode == "" {
		return "loopback"
	}
	return n.Mode
}

func (n JailNetwork) EffectiveLoopback() string {
	if n.Loopback != "" {
		return n.Loopback
	}
	if n.EffectiveMode() == "loopback" {
		return "bastille0"
	}
	return ""
}

// EffectiveDataset renvoie le dataset qui porte Bastille.
func (j Jails) EffectiveDataset(s Storage) string {
	if j.Dataset != "" {
		return j.Dataset
	}
	return s.JailsDataset
}

func (j Jails) EffectivePrefix() string {
	if j.Prefix == "" {
		return "bastille"
	}
	return strings.Trim(j.Prefix, "/")
}

// DatasetMountpoint retrouve le point de montage déclaré du dataset.
func (j Jails) DatasetMountpoint(s Storage) (string, bool) {
	target := j.EffectiveDataset(s)
	if target == "" {
		return "", false
	}
	for _, p := range s.Pools {
		if p.Name == target {
			if p.Mountpoint != "" {
				return p.Mountpoint, true
			}
			return "/mnt/" + p.Name, true
		}
		for _, d := range p.Datasets {
			if d.Name == target {
				if d.Mountpoint != "" {
					return d.Mountpoint, true
				}
				return "/mnt/" + d.Name, true
			}
		}
	}
	return "", false
}

// BastillePrefix renvoie le répertoire racine Bastille sur le disque data.
func (j Jails) BastillePrefix(s Storage) (string, bool) {
	mp, ok := j.DatasetMountpoint(s)
	if !ok {
		return "", false
	}
	return strings.TrimRight(mp, "/") + "/" + j.EffectivePrefix(), true
}

// ZFSDataset renvoie le dataset ZFS Bastille (parent + préfixe).
func (j Jails) ZFSDataset(s Storage) (string, bool) {
	target := j.EffectiveDataset(s)
	if target == "" {
		return "", false
	}
	pool := strings.SplitN(target, "/", 2)[0]
	rel := strings.TrimPrefix(target, pool)
	rel = strings.TrimPrefix(rel, "/")
	zfsPrefix := j.EffectivePrefix()
	if rel != "" {
		zfsPrefix = rel + "/" + zfsPrefix
	}
	return pool + "/" + zfsPrefix, true
}

// Default décrit le premier démarrage : pas de configuration sur la clé,
// DHCP partout, seuls sshd et l'UI actifs, aucun pool ZFS monté.
func Default() *Config {
	return &Config{
		SchemaVersion: CurrentSchemaVersion,
		System:        System{Hostname: "nas", Domain: "local"},
		Services: Services{
			SSH: SSH{Enable: true},
			UI:  UI{Enable: true, Listen: "0.0.0.0", Port: 8181},
		},
	}
}

// LoadOrDefault lit config.json, ou renvoie Default() si le fichier n'existe
// pas encore (premier démarrage).
func LoadOrDefault(path string) (*Config, error) {
	c, err := Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	return c, err
}

// Load lit le JSON. Les clés préfixées par '_' (documentation embarquée) et
// les champs inconnus sont ignorés par encoding/json : c'est volontaire.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("lecture %s: %w", path, err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("configuration %s invalide: %w", path, err)
	}
	return &c, nil
}

// Validate vérifie le minimum avant de générer quoi que ce soit.
func Validate(c *Config) error {
	if c.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("schema_version %d non pris en charge (attendu %d)", c.SchemaVersion, CurrentSchemaVersion)
	}
	if c.System.Hostname == "" {
		return fmt.Errorf("system.hostname est vide")
	}
	if err := validateNetwork(c.Network); err != nil {
		return err
	}
	// Un pool n'est requis que si un service qui en dépend est activé.
	if !c.Storage.HasPools() &&
		(c.Services.NFS.Enable || c.Services.SMB.Enable || c.Services.ISCSI.Enable) {
		return fmt.Errorf("storage.pools requis pour NFS/SMB/iSCSI")
	}
	seenPools := make(map[string]bool, len(c.Storage.Pools))
	for _, p := range c.Storage.Pools {
		if p.Name == "" {
			return fmt.Errorf("pool sans nom")
		}
		if seenPools[p.Name] {
			return fmt.Errorf("pool dupliqué: %s", p.Name)
		}
		seenPools[p.Name] = true
		for _, d := range p.Datasets {
			if d.Name == "" {
				return fmt.Errorf("dataset sans nom dans %s", p.Name)
			}
			if err := validateSnapshotPolicy(d.Snapshot); err != nil {
				return fmt.Errorf("dataset %s: %w", d.Name, err)
			}
		}
	}
	if c.Services.UI.Port <= 0 || c.Services.UI.Port > 65535 {
		return fmt.Errorf("ui.port invalide: %d", c.Services.UI.Port)
	}
	if c.Services.SSH.SFTP {
		if err := validateAccountHome(c.Services.SSH.SFTPRoot); err != nil {
			return fmt.Errorf("services.ssh.sftp_root: %w", err)
		}
	}
	if err := validateSMB(c.Services.SMB); err != nil {
		return err
	}
	if err := validateNFS(c.Services.NFS); err != nil {
		return err
	}
	if err := validateJails(c.Jails, c.Storage); err != nil {
		return err
	}
	if err := validateCron(c.System.Cron); err != nil {
		return err
	}
	if err := validateSmart(c.System.Smart); err != nil {
		return err
	}
	if err := validateISCSI(c.Services.ISCSI); err != nil {
		return err
	}
	if err := validateVMs(c.VMs); err != nil {
		return err
	}

	// Identités : UID uniques, GID parmi ceux déclarés. C'est ce qui garantit
	// la même numérotation entre SFTP, SMB et NFS.
	// Comptes : facultatifs au premier démarrage (aucun utilisateur déclaré).
	if len(c.Accounts.Users) == 0 && c.Accounts.Group == "" {
		return nil
	}
	if c.Accounts.Group == "" || c.Accounts.GID <= 0 {
		return fmt.Errorf("accounts.group / accounts.gid invalides")
	}
	if c.Accounts.SFTPGroup == "" || c.Accounts.SFTPGID <= 0 {
		return fmt.Errorf("accounts.sftp_group / accounts.sftp_gid invalides")
	}
	if !accountNameRE.MatchString(c.Accounts.Group) || !accountNameRE.MatchString(c.Accounts.SFTPGroup) {
		return fmt.Errorf("nom de groupe invalide")
	}
	if c.Accounts.Group == c.Accounts.SFTPGroup || c.Accounts.GID == c.Accounts.SFTPGID {
		return fmt.Errorf("les groupes principal et SFTP doivent être distincts")
	}
	seen := make(map[int]bool, len(c.Accounts.Users))
	for _, u := range c.Accounts.Users {
		if !accountNameRE.MatchString(u.Name) || u.UID <= 0 {
			return fmt.Errorf("compte incomplet ou nom invalide: %+v", u)
		}
		if err := validateAccountHome(u.Home); err != nil {
			return fmt.Errorf("compte %s: %w", u.Name, err)
		}
		if strings.ContainsAny(u.PasswordHash, ":\r\n") {
			return fmt.Errorf("compte %s: password_hash invalide", u.Name)
		}
		if seen[u.UID] {
			return fmt.Errorf("UID dupliqué: %d (%s)", u.UID, u.Name)
		}
		seen[u.UID] = true
		if u.GID != c.Accounts.GID && u.GID != c.Accounts.SFTPGID {
			return fmt.Errorf("GID %d de %s n'est pas déclaré", u.GID, u.Name)
		}
	}
	return nil
}

// validateAccountHome applique la même règle que nasctl.accounts-apply : un
// chemin relatif est préfixé par /mnt, et le résultat doit rester sous /mnt.
func validateAccountHome(home string) error {
	home = strings.TrimSpace(home)
	if home == "" {
		return fmt.Errorf("home vide")
	}
	if !strings.HasPrefix(home, "/") {
		home = "/mnt/" + home
	}
	if !strings.HasPrefix(home, "/mnt/") || strings.Contains(home, "..") {
		return fmt.Errorf("home invalide: %q (attendu sous /mnt)", home)
	}
	return nil
}

var (
	smbSizeRE      = regexp.MustCompile(`^[0-9]+([KMGTP]?)$`)
	smbInterfaceRE = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
	accountNameRE  = regexp.MustCompile(`^[a-z_][a-z0-9._-]{0,31}$`)
)

var smbProtocols = map[string]bool{
	"NT1":     true,
	"SMB2_02": true, "SMB2_10": true, "SMB2_22": true, "SMB2_24": true,
	"SMB3_00": true, "SMB3_02": true, "SMB3_10": true, "SMB3_11": true,
}

func validateSMBSingleLine(field, value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("smb.%s: saut de ligne interdit", field)
	}
	return nil
}

func validateSMB(s SMB) error {
	if s.NetBIOSName != "" && !smbNetBIOSRE.MatchString(s.NetBIOSName) {
		return fmt.Errorf("smb.netbios_name invalide: %q (15 caractères max)", s.NetBIOSName)
	}
	for _, field := range []struct{ name, value string }{
		{"workgroup", s.Workgroup}, {"server_string", s.ServerString},
		{"wins_server", s.WINSServer}, {"hosts_allow", s.HostsAllow},
		{"hosts_deny", s.HostsDeny}, {"guest_account", s.GuestAccount},
	} {
		if err := validateSMBSingleLine(field.name, field.value); err != nil {
			return err
		}
	}
	if s.WINSSupport && s.WINSServer != "" {
		return fmt.Errorf("smb: wins_support et wins_server sont exclusifs")
	}
	if s.BindInterfaces && len(s.Interfaces) == 0 {
		return fmt.Errorf("smb: bind_interfaces_only exige au moins une interface")
	}
	if s.MinProtocol != "" && !smbProtocols[s.MinProtocol] {
		return fmt.Errorf("smb.min_protocol invalide: %q", s.MinProtocol)
	}
	if s.MaxProtocol != "" && !smbProtocols[s.MaxProtocol] {
		return fmt.Errorf("smb.max_protocol invalide: %q", s.MaxProtocol)
	}
	if s.LogLevel < 0 || s.LogLevel > 10 {
		return fmt.Errorf("smb.log_level doit être entre 0 et 10")
	}
	switch s.MapToGuest {
	case "", "Never", "Bad User", "Bad Password":
	default:
		return fmt.Errorf("smb.map_to_guest invalide: %q", s.MapToGuest)
	}
	if s.UnixCharset != "" && !smbCharsetRE.MatchString(s.UnixCharset) {
		return fmt.Errorf("smb.unix_charset invalide: %q", s.UnixCharset)
	}
	if s.DOSCharset != "" && !smbCharsetRE.MatchString(s.DOSCharset) {
		return fmt.Errorf("smb.dos_charset invalide: %q", s.DOSCharset)
	}
	for _, iface := range s.Interfaces {
		if !smbInterfaceRE.MatchString(iface) {
			return fmt.Errorf("smb.interfaces: %q invalide", iface)
		}
	}
	if err := validateSMBExtra(s.Extra); err != nil {
		return err
	}

	seen := make(map[string]bool, len(s.Shares))
	for _, share := range s.Shares {
		if !smbShareNameRE.MatchString(share.Name) {
			return fmt.Errorf("partage SMB invalide: %q", share.Name)
		}
		key := strings.ToLower(share.Name)
		if seen[key] {
			return fmt.Errorf("partage SMB dupliqué: %s", share.Name)
		}
		seen[key] = true
		if share.Path == "" {
			return fmt.Errorf("partage %s: chemin vide", share.Name)
		}
		host := share.HostPath()
		if !strings.HasPrefix(host, "/mnt/") || host == "/mnt/" || strings.Contains(host, "..") ||
			strings.ContainsAny(host, "\r\n") {
			return fmt.Errorf("partage %s: chemin invalide %q (attendu sous /mnt)", share.Name, share.Path)
		}
		for _, field := range []struct{ name, value string }{
			{"comment", share.Comment}, {"valid_users", share.ValidUsers},
			{"invalid_users", share.InvalidUsers}, {"read_list", share.ReadList},
			{"write_list", share.WriteList}, {"admin_users", share.AdminUsers},
			{"hosts_allow", share.HostsAllow}, {"hosts_deny", share.HostsDeny},
			{"force_user", share.ForceUser}, {"force_group", share.ForceGroup},
			{"hide_files", share.HideFiles}, {"veto_files", share.VetoFiles},
			{"recycle_exclude", share.RecycleExclude}, {"shadow_format", share.ShadowFormat},
		} {
			if err := validateSMBSingleLine(field.name, field.value); err != nil {
				return fmt.Errorf("partage %s: %w", share.Name, err)
			}
		}
		if share.MaxConnections < 0 {
			return fmt.Errorf("partage %s: max_connections négatif", share.Name)
		}
		for _, mask := range []struct{ name, value string }{
			{"create_mask", share.CreateMask}, {"directory_mask", share.DirectoryMask},
		} {
			if mask.value != "" && !smbMaskRE.MatchString(mask.value) {
				return fmt.Errorf("partage %s: %s invalide %q", share.Name, mask.name, mask.value)
			}
		}
		if share.GuestOnly && !share.GuestOK {
			return fmt.Errorf("partage %s: guest_only exige guest_ok", share.Name)
		}
		if share.RecycleRepository != "" {
			repo := share.RecycleRepository
			if strings.HasPrefix(repo, "/") || strings.Contains(repo, "..") || strings.ContainsAny(repo, "\r\n") {
				return fmt.Errorf("partage %s: recycle_repository invalide %q", share.Name, repo)
			}
		}
		if share.TimeMachineMaxSize != "" && !smbSizeRE.MatchString(share.TimeMachineMaxSize) {
			return fmt.Errorf("partage %s: time_machine_max_size invalide %q", share.Name, share.TimeMachineMaxSize)
		}
		if share.ShadowCopy && share.ShadowFormat != "" && !strings.Contains(share.ShadowFormat, "%") {
			return fmt.Errorf("partage %s: shadow_format doit contenir un format strftime", share.Name)
		}
		if err := validateSMBExtra(share.Extra); err != nil {
			return fmt.Errorf("partage %s: %w", share.Name, err)
		}
	}
	return nil
}

func validCIDR(value string, ipv6 bool) bool {
	ip, _, err := net.ParseCIDR(value)
	if err != nil {
		return false
	}
	return (ip.To4() == nil) == ipv6
}

func validateNetwork(n Network) error {
	if n.Interface != "" && !smbInterfaceRE.MatchString(n.Interface) {
		return fmt.Errorf("network.interface invalide: %q", n.Interface)
	}
	if strings.ContainsRune(n.PFExtra, '\x00') {
		return fmt.Errorf("network.pf_extra contient un caractère NUL")
	}
	switch n.EffectiveIPv4Mode() {
	case "dhcp":
		// Premier démarrage : interface vide = DHCP sur toutes les interfaces.
	case "static":
		if n.Interface == "" {
			return fmt.Errorf("network.interface est requis en IPv4 statique")
		}
		if !validCIDR(n.IPv4, false) {
			return fmt.Errorf("network.ipv4 invalide: %q (attendu CIDR IPv4)", n.IPv4)
		}
	case "none":
	default:
		return fmt.Errorf("network.ipv4_mode invalide: %q", n.IPv4Mode)
	}
	if n.Gateway != "" {
		ip := net.ParseIP(n.Gateway)
		if ip == nil || ip.To4() == nil {
			return fmt.Errorf("network.gateway invalide: %q", n.Gateway)
		}
	}
	switch n.EffectiveIPv6Mode() {
	case "off":
	case "slaac":
		if n.Interface == "" {
			return fmt.Errorf("network.interface est requis en IPv6 SLAAC : sélectionnez une interface, pas « DHCP sur toutes »")
		}
	case "static":
		if n.Interface == "" {
			return fmt.Errorf("network.interface est requis en IPv6 statique : sélectionnez une interface, pas « DHCP sur toutes »")
		}
		if strings.TrimSpace(n.IPv6) == "" {
			return fmt.Errorf("network.ipv6 est requis en mode statique (CIDR IPv6, ex. 2001:db8::10/64)")
		}
		if !validCIDR(n.IPv6, true) {
			return fmt.Errorf("network.ipv6 invalide: %q (attendu CIDR IPv6, ex. 2001:db8::10/64)", n.IPv6)
		}
	default:
		return fmt.Errorf("network.ipv6_mode invalide: %q", n.IPv6Mode)
	}
	if n.IPv6Gateway != "" {
		ip := net.ParseIP(n.IPv6Gateway)
		if ip == nil || ip.To4() != nil {
			return fmt.Errorf("network.ipv6_gateway invalide: %q", n.IPv6Gateway)
		}
	}
	for _, dns := range n.DNS {
		if net.ParseIP(strings.TrimSpace(dns)) == nil {
			return fmt.Errorf("network.dns invalide: %q", dns)
		}
	}
	return nil
}

func validateNFS(n NFS) error {
	seen := map[string]bool{}
	for _, e := range n.Exports {
		host := e.HostPath()
		if !strings.HasPrefix(host, "/mnt/") || host == "/mnt/" ||
			strings.Contains(host, "..") || strings.ContainsAny(host, " \t\r\n") {
			return fmt.Errorf("export %q: chemin invalide (attendu sous /mnt)", e.Path)
		}
		if seen[host] {
			return fmt.Errorf("export dupliqué: %s", host)
		}
		seen[host] = true
		if e.Clients == "" || strings.ContainsAny(e.Clients, "\r\n") {
			return fmt.Errorf("export %s: clients invalides", host)
		}
		if e.Options == "" || strings.HasPrefix(e.Options, "-") ||
			strings.ContainsAny(e.Options, " \t\r\n") {
			return fmt.Errorf("export %s: options invalides", host)
		}
	}
	return nil
}

var (
	bastillePrefixRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*(/[A-Za-z0-9][A-Za-z0-9_.-]*)*$`)
	jailNameRE       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	jailReleaseRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

func validateJailIP(value string) bool {
	if value == "" || value == "inherit" || value == "ip_hostname" {
		return true
	}
	return net.ParseIP(value) != nil
}

func validateJails(j Jails, s Storage) error {
	if j.Prefix != "" && !bastillePrefixRE.MatchString(j.Prefix) {
		return fmt.Errorf("jails.prefix invalide: %q", j.Prefix)
	}
	if j.Release != "" && !jailReleaseRE.MatchString(j.Release) {
		return fmt.Errorf("jails.release invalide: %q", j.Release)
	}
	if j.BootstrapArchives != "" && strings.ContainsAny(j.BootstrapArchives, "\r\n") {
		return fmt.Errorf("jails.bootstrap_archives: saut de ligne interdit")
	}
	if j.URL != "" && strings.ContainsAny(j.URL, "\r\n") {
		return fmt.Errorf("jails.url: saut de ligne interdit")
	}
	if ds := j.EffectiveDataset(s); ds != "" {
		if _, ok := j.DatasetMountpoint(s); !ok {
			return fmt.Errorf("dataset Bastille non déclaré dans storage: %s", ds)
		}
	} else if j.Enable {
		return fmt.Errorf("jails.dataset (ou storage.jails_dataset) est requis")
	}
	if j.Enable && j.Release == "" {
		return fmt.Errorf("jails.release est requis quand les jails sont activées")
	}

	n := j.Network
	switch n.EffectiveMode() {
	case "loopback":
		if n.Shared != "" {
			return fmt.Errorf("jails.network: loopback et shared sont exclusifs")
		}
	case "shared":
		if n.Shared == "" {
			return fmt.Errorf("jails.network.shared est requis en mode shared")
		}
		if n.Loopback != "" {
			return fmt.Errorf("jails.network: shared et loopback sont exclusifs")
		}
	case "vnet":
		if n.Loopback != "" && n.Shared != "" {
			return fmt.Errorf("jails.network: loopback et shared sont exclusifs")
		}
	default:
		return fmt.Errorf("jails.network.mode invalide: %q", n.Mode)
	}
	if n.VnetType != "" && n.VnetType != "if_bridge" && n.VnetType != "netgraph" {
		return fmt.Errorf("jails.network.vnet_type invalide: %q", n.VnetType)
	}
	if n.Gateway != "" && net.ParseIP(n.Gateway) == nil {
		return fmt.Errorf("jails.network.gateway invalide: %q", n.Gateway)
	}
	if n.Gateway6 != "" && net.ParseIP(n.Gateway6) == nil {
		return fmt.Errorf("jails.network.gateway6 invalide: %q", n.Gateway6)
	}
	for _, field := range []struct{ name, value string }{
		{"interface", n.Interface}, {"shared", n.Shared}, {"loopback", n.Loopback},
		{"pf_ext_if", n.PFExtIf}, {"pf_table", n.PFTable},
	} {
		if field.value != "" && !smbInterfaceRE.MatchString(field.value) {
			return fmt.Errorf("jails.network.%s invalide: %q", field.name, field.value)
		}
	}

	seen := map[string]bool{}
	for _, e := range j.Entries {
		if !jailNameRE.MatchString(e.Name) {
			return fmt.Errorf("jail invalide: %q", e.Name)
		}
		if seen[e.Name] {
			return fmt.Errorf("jail dupliquée: %s", e.Name)
		}
		seen[e.Name] = true
		if e.Release != "" && !jailReleaseRE.MatchString(e.Release) {
			return fmt.Errorf("jail %s: release invalide %q", e.Name, e.Release)
		}
		if !validateJailIP(e.IP) {
			return fmt.Errorf("jail %s: IP invalide %q", e.Name, e.IP)
		}
		if e.Interface != "" && !smbInterfaceRE.MatchString(e.Interface) {
			return fmt.Errorf("jail %s: interface invalide %q", e.Name, e.Interface)
		}
		if e.Priority < 0 || e.Priority > 1000 {
			return fmt.Errorf("jail %s: priority doit être entre 0 et 1000", e.Name)
		}
		if e.Type != "" && e.Type != "thin" && e.Type != "thick" {
			return fmt.Errorf("jail %s: type invalide %q", e.Name, e.Type)
		}
		if strings.ContainsAny(e.Template, "\r\n") {
			return fmt.Errorf("jail %s: template invalide", e.Name)
		}
		for _, tag := range e.Tags {
			if !jailNameRE.MatchString(tag) {
				return fmt.Errorf("jail %s: tag invalide %q", e.Name, tag)
			}
		}
		for _, mnt := range e.Mounts {
			if err := validateJailMount(mnt); err != nil {
				return fmt.Errorf("jail %s: %w", e.Name, err)
			}
		}
	}
	return nil
}

var snapshotPrefixRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func validateSnapshotPolicy(p SnapshotPolicy) error {
	if !p.Enabled && p.EveryHours == 0 && p.Keep == 0 && p.Prefix == "" {
		return nil
	}
	if p.EveryHours < 0 || p.EveryHours > 8760 {
		return fmt.Errorf("snapshot.every_hours invalide: %d (0-8760)", p.EveryHours)
	}
	if p.Keep < 0 || p.Keep > 3650 {
		return fmt.Errorf("snapshot.keep invalide: %d (0-3650)", p.Keep)
	}
	if p.Prefix != "" && !snapshotPrefixRE.MatchString(p.Prefix) {
		return fmt.Errorf("snapshot.prefix invalide: %q", p.Prefix)
	}
	return nil
}

// validateJailMount vérifie un montage hôte → jail. Le source doit rester sous
// /mnt et la cible être un chemin absolu propre, hors /.bastille.
func validateJailMount(m JailMount) error {
	if !strings.HasPrefix(m.Source, "/mnt/") || strings.Contains(m.Source, "..") ||
		strings.ContainsAny(m.Source, "\r\n") {
		return fmt.Errorf("mount.source invalide: %q (attendu /mnt/...)", m.Source)
	}
	clean := path.Clean(m.Target)
	if !strings.HasPrefix(clean, "/") || clean == "/" || clean == "/.bastille" ||
		strings.HasPrefix(clean, "/.bastille/") || strings.Contains(m.Target, "..") ||
		strings.ContainsAny(m.Target, "\r\n") {
		return fmt.Errorf("mount.target invalide: %q", m.Target)
	}
	return nil
}

var cronUserRE = regexp.MustCompile(`^[a-z_][a-z0-9._-]{0,31}$`)

func validateCron(jobs []CronJob) error {
	seen := map[string]bool{}
	for _, j := range jobs {
		if !jailNameRE.MatchString(j.Name) {
			return fmt.Errorf("cron %q: nom invalide", j.Name)
		}
		if seen[j.Name] {
			return fmt.Errorf("cron dupliqué: %s", j.Name)
		}
		seen[j.Name] = true
		fields := strings.Fields(j.Schedule)
		if len(fields) != 5 {
			return fmt.Errorf("cron %s: planification invalide %q (5 champs)", j.Name, j.Schedule)
		}
		for _, f := range fields {
			if !cronFieldRE.MatchString(f) {
				return fmt.Errorf("cron %s: planification invalide %q", j.Name, j.Schedule)
			}
		}
		if strings.TrimSpace(j.Command) == "" || strings.ContainsAny(j.Command, "\r\n") {
			return fmt.Errorf("cron %s: commande vide ou multi-ligne", j.Name)
		}
		if j.User != "" && !cronUserRE.MatchString(j.User) {
			return fmt.Errorf("cron %s: utilisateur invalide %q", j.Name, j.User)
		}
	}
	return nil
}

var cronFieldRE = regexp.MustCompile(`^[0-9A-Za-z*/,-]+$`)

var webhookRE = regexp.MustCompile(`^https?://[^\s]+$`)

func validateSmart(s SmartConfig) error {
	if !s.Enabled && s.EveryHours == 0 && s.WarningTemp == 0 && s.CriticalTemp == 0 && s.Webhook == "" {
		return nil
	}
	if s.EveryHours < 0 || s.EveryHours > 8760 {
		return fmt.Errorf("system.smart.every_hours invalide: %d (1-8760)", s.EveryHours)
	}
	for name, v := range map[string]int{"warning_temp": s.WarningTemp, "critical_temp": s.CriticalTemp} {
		if v < 0 || v > 120 {
			return fmt.Errorf("system.smart.%s invalide: %d (0-120)", name, v)
		}
	}
	if s.WarningTemp > 0 && s.CriticalTemp > 0 && s.WarningTemp >= s.CriticalTemp {
		return fmt.Errorf("system.smart: warning_temp doit être inférieur à critical_temp")
	}
	if s.Webhook != "" && !webhookRE.MatchString(s.Webhook) {
		return fmt.Errorf("system.smart.webhook invalide: %q (http(s) attendu)", s.Webhook)
	}
	if s.SelfTest != "" && !smartSelfTestRE.MatchString(s.SelfTest) {
		return fmt.Errorf("system.smart.self_test invalide: %q", s.SelfTest)
	}
	return nil
}

var smartSelfTestRE = regexp.MustCompile(`^[SLT0-9/.,()|*+-]+$`)

var iscsiNameRE = regexp.MustCompile(`^iqn\.[0-9]{4}-[0-9]{2}\.[A-Za-z0-9.-]+:[A-Za-z0-9._:-]+$`)
var iscsiZvolRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]*(/[A-Za-z0-9][A-Za-z0-9_.:-]*)+$`)

func validateISCSI(s ISCSI) error {
	seen := map[string]bool{}
	for _, t := range s.Targets {
		if !iscsiNameRE.MatchString(t.Name) {
			return fmt.Errorf("iscsi: nom de cible invalide %q (IQN attendu, ex. iqn.2026-12.local.nas:disk0)", t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("iscsi: cible dupliquée %s", t.Name)
		}
		seen[t.Name] = true
		if !iscsiZvolRE.MatchString(t.Zvol) || strings.Contains(t.Zvol, "..") {
			return fmt.Errorf("iscsi: zvol invalide %q", t.Zvol)
		}
	}
	return nil
}

var (
	vmNameRE   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	vmSizeRE   = regexp.MustCompile(`^[0-9]+[MG]$`)
	vmLoaderRE = regexp.MustCompile(`^(uefi|bhyveload|grub)$`)
)

func validateVMs(v VMs) error {
	if !v.Enable && v.Dataset == "" && len(v.Entries) == 0 {
		return nil
	}
	if v.Dataset != "" && !iscsiZvolRE.MatchString(v.Dataset) {
		return fmt.Errorf("vms.dataset invalide: %q", v.Dataset)
	}
	if v.Enable && v.Dataset == "" {
		return fmt.Errorf("vms.dataset est requis quand les VM sont activées")
	}
	if v.Switch != "" && !smbInterfaceRE.MatchString(v.Switch) {
		return fmt.Errorf("vms.switch invalide: %q", v.Switch)
	}
	if v.Interface != "" && !smbInterfaceRE.MatchString(v.Interface) {
		return fmt.Errorf("vms.interface invalide: %q", v.Interface)
	}
	seen := map[string]bool{}
	for _, e := range v.Entries {
		if !vmNameRE.MatchString(e.Name) {
			return fmt.Errorf("vm: nom invalide %q", e.Name)
		}
		if seen[e.Name] {
			return fmt.Errorf("vm dupliquée: %s", e.Name)
		}
		seen[e.Name] = true
		if e.CPUs < 0 || e.CPUs > 64 {
			return fmt.Errorf("vm %s: cpus doit être entre 1 et 64", e.Name)
		}
		if e.Memory != "" && !vmSizeRE.MatchString(e.Memory) {
			return fmt.Errorf("vm %s: memory invalide %q (ex. 2G)", e.Name, e.Memory)
		}
		if e.Disk != "" && !vmSizeRE.MatchString(e.Disk) {
			return fmt.Errorf("vm %s: disk invalide %q (ex. 20G)", e.Name, e.Disk)
		}
		if e.Loader != "" && !vmLoaderRE.MatchString(e.Loader) {
			return fmt.Errorf("vm %s: loader invalide %q (uefi|bhyveload|grub)", e.Name, e.Loader)
		}
		if strings.ContainsAny(e.Template, "\r\n") {
			return fmt.Errorf("vm %s: template invalide", e.Name)
		}
	}
	return nil
}
