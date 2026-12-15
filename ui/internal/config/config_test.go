package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadExample(t *testing.T) {
	path := filepath.Join("..", "..", "..", "config", "example.json")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	if c.System.Hostname != "nas" || len(c.Storage.Pools) != 2 {
		t.Fatalf("exemple mal lu: hostname=%q pools=%+v", c.System.Hostname, c.Storage.Pools)
	}
	if c.Storage.Pools[0].Name != "datassd" || c.Storage.Pools[1].Name != "zdata" {
		t.Fatalf("pools inattendus: %+v", c.Storage.Pools)
	}
	if len(c.Jails.Entries) != 1 {
		t.Fatalf("jails: attendu 1, obtenu %d", len(c.Jails.Entries))
	}
	if c.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("schema_version: attendu %d, obtenu %d", CurrentSchemaVersion, c.SchemaVersion)
	}
	if c.Accounts.GID != 2000 || len(c.Accounts.Users) != 1 || c.Accounts.Users[0].UID != 2101 {
		t.Fatalf("comptes mal lus: %+v", c.Accounts)
	}
}

func exampleConfig(t *testing.T) *Config {
	t.Helper()
	c, err := Load(filepath.Join("..", "..", "..", "config", "example.json"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDefaultFirstBoot(t *testing.T) {
	c, err := LoadOrDefault(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	if !c.Services.SSH.Enable || !c.Services.UI.Enable {
		t.Fatal("ssh et ui doivent être actifs au premier démarrage")
	}
	if c.Services.NFS.Enable || c.Services.SMB.Enable || c.Services.ISCSI.Enable {
		t.Fatal("aucun autre service ne doit être actif au premier démarrage")
	}
	if c.Storage.Pool != "" {
		t.Fatal("aucun pool ZFS ne doit être déclaré au premier démarrage")
	}
}

func TestSchemaVersionRejectsUnknown(t *testing.T) {
	c := exampleConfig(t)
	c.SchemaVersion = CurrentSchemaVersion + 1
	if err := Validate(c); err == nil {
		t.Fatal("une schema_version inconnue doit être refusée")
	}
}

func TestAccountsValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Accounts.Users = append(c.Accounts.Users, AccountUser{
		Name: "bob", UID: 2101, GID: 2000, Home: "tank/data/users/bob",
	})
	if err := Validate(c); err == nil {
		t.Fatal("un UID dupliqué doit être refusé")
	}

	c = exampleConfig(t)
	c.Accounts.Users[0].GID = 9999
	if err := Validate(c); err == nil {
		t.Fatal("un GID non déclaré doit être refusé")
	}
}

func TestNFSValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Services.NFS.Exports[0].Path = "/etc"
	if err := Validate(c); err == nil {
		t.Fatal("un export hors de /mnt doit être refusé")
	}

	c = exampleConfig(t)
	c.Services.NFS.Exports[0].Clients = "192.168.1.0/24\nall"
	if err := Validate(c); err == nil {
		t.Fatal("un client avec saut de ligne doit être refusé")
	}

	c = exampleConfig(t)
	c.Services.NFS.Exports[0].Options = "rw sync"
	if err := Validate(c); err == nil {
		t.Fatal("des options avec espace doivent être refusées")
	}
}

func TestAccountPasswordHashValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Accounts.Users[0].PasswordHash = "$6$abc\ninjected"
	if err := Validate(c); err == nil {
		t.Fatal("un hash avec saut de ligne doit être refusé")
	}
}

func TestSFTPRootValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Services.SSH.SFTP = true
	c.Services.SSH.SFTPRoot = "/etc"
	if err := Validate(c); err == nil {
		t.Fatal("une racine SFTP hors de /mnt doit être refusée")
	}
}

func TestAccountHomeValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Accounts.Users[0].Home = "/etc/passwd"
	if err := Validate(c); err == nil {
		t.Fatal("un home hors de /mnt doit être refusé")
	}
	c = exampleConfig(t)
	c.Accounts.Users[0].Home = "tank/../etc"
	if err := Validate(c); err == nil {
		t.Fatal("un home avec .. doit être refusé")
	}
}

func TestSMBValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Services.SMB.WINSSupport = true
	c.Services.SMB.WINSServer = "192.168.1.1"
	if err := Validate(c); err == nil {
		t.Fatal("wins_support et wins_server doivent être exclusifs")
	}

	c = exampleConfig(t)
	c.Services.SMB.BindInterfaces = true
	c.Services.SMB.Interfaces = nil
	if err := Validate(c); err == nil {
		t.Fatal("bind_interfaces_only sans interface doit être refusé")
	}

	c = exampleConfig(t)
	c.Services.SMB.Shares[0].Path = "/etc"
	if err := Validate(c); err == nil {
		t.Fatal("un partage hors /mnt doit être refusé")
	}

	c = exampleConfig(t)
	c.Services.SMB.Shares = append(c.Services.SMB.Shares, SMShare{Name: "PUBLIC", Path: "tank/data/public"})
	if err := Validate(c); err == nil {
		t.Fatal("un doublon insensible à la casse doit être refusé")
	}

	c = exampleConfig(t)
	c.Services.SMB.Shares[0].GuestOnly = true
	c.Services.SMB.Shares[0].GuestOK = false
	if err := Validate(c); err == nil {
		t.Fatal("guest_only exige guest_ok")
	}

	c = exampleConfig(t)
	c.Services.SMB.Shares[0].CreateMask = "0999"
	if err := Validate(c); err == nil {
		t.Fatal("un masque non octal doit être refusé")
	}

	c = exampleConfig(t)
	c.Services.SMB.Shares[0].Extra = "[section]"
	if err := Validate(c); err == nil {
		t.Fatal("une section dans extra doit être refusée")
	}

	c = exampleConfig(t)
	no := false
	c.Services.SMB.Shares[0].Browseable = &no
	c.Services.SMB.Shares[0].ValidUsers = "alice bob"
	c.Services.SMB.Shares[0].ZFSACL = true
	c.Services.SMB.Shares[0].Recycle = true
	c.Services.SMB.Shares[0].ShadowCopy = true
	c.Services.SMB.Shares[0].ShadowFormat = "auto-%Y-%m-%d-%H%M"
	if err := Validate(c); err != nil {
		t.Fatalf("partage complet refusé: %v", err)
	}
	if c.Services.SMB.Shares[0].IsBrowseable() {
		t.Fatal("browseable=false mal interprété")
	}
}

func TestNetworkValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Network = Network{Interface: "", IPv4Mode: "dhcp", DNS: []string{"192.168.1.1", "2001:4860:4860::8888"}}
	if err := Validate(c); err != nil {
		t.Fatalf("DHCP + DNS mixtes refusé: %v", err)
	}
	c.Network = Network{Interface: "em0", IPv4Mode: "static", IPv4: "192.168.1.10/24", Gateway: "192.168.1.1"}
	if err := Validate(c); err != nil {
		t.Fatalf("IPv4 statique refusé: %v", err)
	}
	c.Network.IPv4 = "2001:db8::1/64"
	if err := Validate(c); err == nil {
		t.Fatal("CIDR IPv6 dans ipv4 doit être refusé")
	}
	c.Network = Network{Interface: "em0", IPv4Mode: "static", IPv4: "192.168.1.10/24", IPv6Mode: "static", IPv6: "192.168.1.10/24"}
	if err := Validate(c); err == nil {
		t.Fatal("CIDR IPv4 dans ipv6 doit être refusé")
	}
	c.Network = Network{Interface: "em0", IPv4Mode: "dhcp", IPv6Mode: "slaac"}
	if err := Validate(c); err != nil {
		t.Fatalf("SLAAC refusé: %v", err)
	}
	c.Network = Network{Interface: "", IPv6Mode: "slaac"}
	if err := Validate(c); err == nil {
		t.Fatal("SLAAC sans interface doit être refusé")
	}
	c.Network = Network{Interface: "em0", IPv4Mode: "dhcp", DNS: []string{"pas-une-ip"}}
	if err := Validate(c); err == nil {
		t.Fatal("DNS invalide accepté")
	}
}

func TestJailsPaths(t *testing.T) {
	c := exampleConfig(t)
	if got := c.Jails.EffectiveDataset(c.Storage); got != "zdata/jails" {
		t.Fatalf("dataset=%q", got)
	}
	if mp, ok := c.Jails.DatasetMountpoint(c.Storage); !ok || mp != "/mnt/zdata/jails" {
		t.Fatalf("mountpoint=%q ok=%v", mp, ok)
	}
	if prefix, ok := c.Jails.BastillePrefix(c.Storage); !ok || prefix != "/mnt/zdata/jails/bastille" {
		t.Fatalf("prefix=%q ok=%v", prefix, ok)
	}
	if zfs, ok := c.Jails.ZFSDataset(c.Storage); !ok || zfs != "zdata/jails/bastille" {
		t.Fatalf("zfs dataset=%q ok=%v", zfs, ok)
	}
}

func TestJailsNetworkValidation(t *testing.T) {
	c := exampleConfig(t)
	c.Jails.Network = JailNetwork{Mode: "loopback", Loopback: "bastille0", Shared: "em0"}
	if err := Validate(c); err == nil {
		t.Fatal("loopback et shared doivent être exclusifs")
	}
	c.Jails.Network = JailNetwork{Mode: "shared", Shared: ""}
	if err := Validate(c); err == nil {
		t.Fatal("le mode shared exige une interface")
	}
	c.Jails.Network = JailNetwork{Mode: "loopback", Loopback: "bastille0", Gateway: "192.168.1.1"}
	if err := Validate(c); err != nil {
		t.Fatalf("configuration réseau valide refusée: %v", err)
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("un JSON invalide doit renvoyer une erreur")
	}
}

func TestValidateRequiresPool(t *testing.T) {
	c := &Config{}
	c.System.Hostname = "nas"
	c.Services.UI.Port = 8181
	c.Services.NFS.Enable = true
	if err := Validate(c); err == nil {
		t.Fatal("un storage.pools vide doit être refusé quand NFS est actif")
	}
}

func TestValidateCronAndMounts(t *testing.T) {
	c := Default()
	c.System.Cron = []CronJob{{Name: "ok", Schedule: "30 2 * * *", Command: "/bin/true", Enabled: true}}
	if err := Validate(c); err != nil {
		t.Fatalf("cron valide refusé: %v", err)
	}
	c.System.Cron[0].Schedule = "bad"
	if err := Validate(c); err == nil {
		t.Fatal("planification invalide acceptée")
	}
	c = Default()
	c.System.Cron = []CronJob{{Name: "nl", Schedule: "* * * * *", Command: "true\nrm -rf /", Enabled: true}}
	if err := Validate(c); err == nil {
		t.Fatal("commande multi-ligne acceptée")
	}

	c = Default()
	c.Jails = Jails{Entries: []JailEntry{{Name: "kopia", IP: "inherit", Mounts: []JailMount{{
		Source: "/mnt/tank/data", Target: "/data", ReadOnly: true,
	}}}}}
	if err := validateJailMount(c.Jails.Entries[0].Mounts[0]); err != nil {
		t.Fatalf("montage valide refusé: %v", err)
	}
	for _, bad := range []JailMount{
		{Source: "/etc", Target: "/data"},
		{Source: "/mnt/tank/data", Target: "/"},
		{Source: "/mnt/tank/data", Target: "/../etc"},
		{Source: "/mnt/tank/data", Target: "/.bastille/x"},
	} {
		if err := validateJailMount(bad); err == nil {
			t.Fatalf("montage invalide accepté: %+v", bad)
		}
	}
}

func TestValidateSmart(t *testing.T) {
	c := Default()
	c.System.Smart = SmartConfig{Enabled: true, EveryHours: 6, WarningTemp: 50, CriticalTemp: 60,
		Webhook: "https://example.invalid/hook"}
	if err := Validate(c); err != nil {
		t.Fatalf("config SMART valide refusée: %v", err)
	}
	c.System.Smart.WarningTemp = 65
	if err := Validate(c); err == nil {
		t.Fatal("warning_temp >= critical_temp accepté")
	}
	c.System.Smart = SmartConfig{Enabled: true, Webhook: "ftp://x"}
	if err := Validate(c); err == nil {
		t.Fatal("webhook non http accepté")
	}
}

func TestValidateISCSI(t *testing.T) {
	c := Default()
	c.Storage.Pools = []Pool{{Name: "tank"}}
	c.Services.ISCSI = ISCSI{Enable: true, Targets: []ISCSITarget{{
		Name: "iqn.2026-12.local.nas:disk0", Zvol: "tank/vol0",
	}}}
	if err := Validate(c); err != nil {
		t.Fatalf("cible valide refusée: %v", err)
	}
	c.Services.ISCSI.Targets[0].Name = "disk0"
	if err := Validate(c); err == nil {
		t.Fatal("nom non-IQN accepté")
	}
	c.Services.ISCSI.Targets[0] = ISCSITarget{Name: "iqn.2026-12.local.nas:disk0", Zvol: "/dev/zvol/x"}
	if err := Validate(c); err == nil {
		t.Fatal("zvol invalide accepté")
	}
}

func TestValidateVMs(t *testing.T) {
	c := Default()
	c.VMs = VMs{Enable: true, Dataset: "tank/vm", Entries: []VMEntry{{
		Name: "web01", CPUs: 2, Memory: "2G", Disk: "20G", Loader: "uefi", Autostart: true,
	}}}
	if err := Validate(c); err != nil {
		t.Fatalf("VM valide refusée: %v", err)
	}
	c.VMs.Entries[0].Name = "Web 01"
	if err := Validate(c); err == nil {
		t.Fatal("nom invalide accepté")
	}
	c.VMs.Entries[0] = VMEntry{Name: "web01", Memory: "2Go"}
	if err := Validate(c); err == nil {
		t.Fatal("mémoire invalide acceptée")
	}
	c.VMs.Entries[0] = VMEntry{Name: "web01", Loader: "pxe"}
	if err := Validate(c); err == nil {
		t.Fatal("loader invalide accepté")
	}
	c.VMs = VMs{Enable: true}
	if err := Validate(c); err == nil {
		t.Fatal("dataset manquant accepté")
	}
}
