package nasctl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func exampleConfig(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "config", "example.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func applyMap(t *testing.T, v map[string]any) string {
	t.Helper()
	root := t.TempDir()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "config.json")
	if err := os.WriteFile(cfg, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ApplyConfig([]string{"--root", root}, cfg); err != nil {
		t.Fatal(err)
	}
	return root
}

func generatedFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("fichier %s absent: %v", rel, err)
	}
	return string(b)
}

func TestApplyConfigPFExtra(t *testing.T) {
	v := exampleConfig(t)
	net := v["network"].(map[string]any)
	net["pf_extra"] = "pass in proto tcp to port 3900"
	root := applyMap(t, v)
	pf := generatedFile(t, root, "etc/pf.conf")
	if !strings.Contains(pf, "# Règles pf supplémentaires") ||
		!strings.Contains(pf, "pass in proto tcp to port 3900") {
		t.Fatalf("pf_extra absent de pf.conf:\n%s", pf)
	}
}

func TestApplyConfigRendersServices(t *testing.T) {
	root := applyMap(t, exampleConfig(t))

	checks := map[string]string{
		"etc/rc.conf.d/nas":               `ifconfig_igb0="inet 192.168.1.10/24"`,
		"etc/resolv.conf":                 "nameserver 1.1.1.1",
		"etc/nas-zfs.conf":                "dataset zdata/jails /mnt/zdata/jails",
		"etc/exports":                     "/mnt/tank/data/public -rw -network 192.168.1.0 -mask 255.255.255.0",
		"etc/ctl.conf":                    "iqn.2026-12.local.nas:disk0",
		"etc/pf.conf":                     "pass in proto tcp to port 8181",
		"usr/local/etc/smb4.conf":         "force group = nasusers",
		"etc/ssh/sshd_config":             "\nMatch Group sftp\n",
		"usr/local/etc/nas-accounts.conf": "user alice 2101 2000 tank/data/users/alice sftp smb",
	}
	for rel, want := range checks {
		got := generatedFile(t, root, rel)
		if !strings.Contains(got, want) {
			t.Fatalf("%s: %q absent de:\n%s", rel, want, got)
		}
	}
	if rc := generatedFile(t, root, "etc/rc.conf.d/nas"); !strings.Contains(rc, `nas_zfs_enable="YES"`) {
		t.Fatalf("nas_zfs_enable manquant:\n%s", rc)
	} else if !strings.Contains(rc, `mountd_flags="-p 875"`) {
		t.Fatalf("mountd_flags doit fixer le port pour pf:\n%s", rc)
	}
	smb := generatedFile(t, root, "usr/local/etc/smb4.conf")
	for _, want := range []string{
		"private dir = /var/db/samba4/private",
		"passdb backend = tdbsam:/var/db/samba4/private/passdb.tdb",
		"Authentification locale uniquement",
	} {
		if !strings.Contains(smb, want) {
			t.Fatalf("%q absent de smb4.conf:\n%s", want, smb)
		}
	}

	// ChrootDirectory et les ports NFSv3 UDP/rpcbind.
	ssh := generatedFile(t, root, "etc/ssh/sshd_config")
	if !strings.Contains(ssh, "ChrootDirectory /mnt/tank/data/users") {
		t.Fatalf("ChrootDirectory absent de:\n%s", ssh)
	}
	if !strings.HasSuffix(strings.TrimSpace(ssh), "X11Forwarding no") {
		t.Fatalf("le bloc Match doit être en fin de fichier:\n%s", ssh)
	}
	pf := generatedFile(t, root, "etc/pf.conf")
	for _, want := range []string{
		"pass in proto { tcp udp } to port { 111 2049 }",
		"pass in proto { tcp udp } to port 875",
	} {
		if !strings.Contains(pf, want) {
			t.Fatalf("%q absent de pf.conf:\n%s", want, pf)
		}
	}
}

func TestRenderSMBAdvanced(t *testing.T) {
	v := exampleConfig(t)
	smb := v["services"].(map[string]any)["smb"].(map[string]any)
	smb["netbios_name"] = "NAS-TEST"
	smb["server_string"] = "NAS Test"
	smb["map_to_guest"] = "Bad User"
	smb["ea_support"] = true
	smb["store_dos_attributes"] = true
	smb["min_protocol"] = "SMB2_10"
	smb["interfaces"] = []any{"em0", "em1"}
	smb["extra"] = "server multi channel support = yes"
	smb["shares"] = []any{map[string]any{
		"name": "full", "comment": "complet", "path": "tank/data/public",
		"browseable": false, "available": true, "readonly": false,
		"guest_ok": true, "valid_users": "alice bob", "create_mask": "0744",
		"zfs_acl": true, "recycle": true, "recycle_repository": ".recycle",
		"recycle_keep_tree": true, "apple": true, "time_machine": true,
		"shadow_copy": true, "shadow_format": "auto-%Y-%m-%d-%H%M",
		"extra": "hide special files = yes",
	}}
	root := applyMap(t, v)
	got := generatedFile(t, root, "usr/local/etc/smb4.conf")
	for _, want := range []string{
		"netbios name = NAS-TEST",
		"server string = NAS Test",
		"map to guest = Bad User",
		"ea support = yes",
		"store dos attributes = yes",
		"server min protocol = SMB2_10",
		"interfaces = em0 em1",
		"server multi channel support = yes",
		"[full]",
		"browseable = no",
		"available = yes",
		"guest ok = yes",
		"valid users = alice bob",
		"create mask = 0744",
		"vfs objects = zfsacl shadow_copy2 recycle fruit streams_xattr",
		"shadow:snapdir = .zfs/snapshot",
		"shadow:format = auto-%Y-%m-%d-%H%M",
		"recycle:repository = .recycle",
		"recycle:keeptree = yes",
		"fruit:time machine = yes",
		"hide special files = yes",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q absent de smb4.conf:\n%s", want, got)
		}
	}
}

func TestRenderNetworkIPv6(t *testing.T) {
	v := exampleConfig(t)
	network := v["network"].(map[string]any)
	network["ipv4_mode"] = "static"
	network["ipv6_mode"] = "static"
	network["ipv6"] = "2001:db8::10/64"
	network["ipv6_gateway"] = "2001:db8::1"
	network["dns"] = []any{"1.1.1.1", "2001:4860:4860::8888"}
	root := applyMap(t, v)

	rc := generatedFile(t, root, "etc/rc.conf.d/nas")
	for _, want := range []string{
		`ifconfig_igb0="inet 192.168.1.10/24"`,
		`ifconfig_igb0_ipv6="inet6 2001:db8::10/64"`,
		`ipv6_defaultrouter="2001:db8::1"`,
		`ipv6_activate_all_interfaces="YES"`,
	} {
		if !strings.Contains(rc, want) {
			t.Fatalf("%q absent de rc.conf:\n%s", want, rc)
		}
	}
	resolv := generatedFile(t, root, "etc/resolv.conf")
	if !strings.Contains(resolv, "nameserver 2001:4860:4860::8888") {
		t.Fatalf("DNS IPv6 absent de resolv.conf:\n%s", resolv)
	}
	pf := generatedFile(t, root, "etc/pf.conf")
	if !strings.Contains(pf, "pass in inet6 proto icmp6 all") {
		t.Fatalf("règle ICMPv6 absente de pf.conf:\n%s", pf)
	}
}

func TestRenderNetworkSLAAC(t *testing.T) {
	v := exampleConfig(t)
	network := v["network"].(map[string]any)
	network["ipv6_mode"] = "slaac"
	network["ipv6"] = ""
	root := applyMap(t, v)
	rc := generatedFile(t, root, "etc/rc.conf.d/nas")
	if !strings.Contains(rc, `ifconfig_igb0_ipv6="inet6 accept_rtadv"`) {
		t.Fatalf("SLAAC absent de rc.conf:\n%s", rc)
	}
	if !strings.Contains(rc, `rtsold_enable="YES"`) {
		t.Fatalf("rtsold absent de rc.conf:\n%s", rc)
	}
}

func TestServicesDisabled(t *testing.T) {
	v := exampleConfig(t)
	services := v["services"].(map[string]any)
	for _, name := range []string{"ssh", "nfs", "smb", "iscsi", "ui"} {
		services[name].(map[string]any)["enable"] = false
	}
	root := applyMap(t, v)

	for _, tc := range []struct{ rel, forbidden string }{
		{"etc/exports", "-rw"},
		{"etc/ctl.conf", "target "},
		{"etc/pf.conf", "pass in proto"},
		{"etc/ssh/sshd_config", "Match Group"},
	} {
		if got := generatedFile(t, root, tc.rel); strings.Contains(got, tc.forbidden) {
			t.Fatalf("%s ne devrait pas contenir %q:\n%s", tc.rel, tc.forbidden, got)
		}
	}
}

func TestSFTPDisabledDoesNotEmitMatchBlock(t *testing.T) {
	v := exampleConfig(t)
	ssh := v["services"].(map[string]any)["ssh"].(map[string]any)
	ssh["sftp"] = false
	root := applyMap(t, v)

	got := generatedFile(t, root, "etc/ssh/sshd_config")
	if strings.Contains(got, "Match Group") {
		t.Fatalf("bloc Match inattendu:\n%s", got)
	}
	if !strings.Contains(got, "Subsystem sftp internal-sftp") {
		t.Fatalf("le sous-système SFTP doit rester présent:\n%s", got)
	}
}

func TestApplyConfigRefusesInvalidConfig(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"system":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ApplyConfig([]string{"--root", root}, cfg); err == nil {
		t.Fatal("une configuration incomplète doit être refusée")
	}
}

func TestExportClientsCIDR(t *testing.T) {
	cases := map[string]string{
		"192.168.1.0/24":       "-network 192.168.1.0 -mask 255.255.255.0",
		"192.168.1.0/24 host1": "-network 192.168.1.0 -mask 255.255.255.0 host1",
		"10.0.0.0/8 all":       "-network 10.0.0.0 -mask 255.0.0.0 all",
		"2001:db8::/64":        "2001:db8::/64",
		"client.example.local": "client.example.local",
	}
	for in, want := range cases {
		if got := exportClients(in); got != want {
			t.Fatalf("exportClients(%q) = %q, attendu %q", in, got, want)
		}
	}
}

func TestRenderExportsWithoutOptions(t *testing.T) {
	c := config.Default()
	c.Services.NFS.Enable = true
	c.Services.NFS.Exports = []config.NFSExport{{Path: "tank/data", Clients: "192.168.1.0/24"}}
	got := renderExports(c)
	want := "/mnt/tank/data -network 192.168.1.0 -mask 255.255.255.0\n"
	if !strings.Contains(got, want) {
		t.Fatalf("exports sans options invalide:\n%s", got)
	}
	if strings.Contains(got, " - ") || strings.HasSuffix(strings.TrimSpace(got), "-") {
		t.Fatalf("exports: option vide rendue:\n%s", got)
	}
}

func TestRenderCron(t *testing.T) {
	c := config.Default()
	c.Storage.Pools = []config.Pool{{Name: "tank", Datasets: []config.Dataset{{
		Name: "tank/data", Snapshot: config.SnapshotPolicy{Enabled: true, EveryHours: 24, Keep: 7},
	}}}}
	c.System.Cron = []config.CronJob{
		{Name: "kopia", Schedule: "30 2 * * *", Command: "/usr/local/bin/kopia snapshot create /data", Enabled: true},
		{Name: "off", Schedule: "* * * * *", Command: "true", Enabled: false},
	}
	out := renderCron(c)
	for _, want := range []string{
		"23 * * * * root /usr/local/bin/nasctl snapshots-auto",
		"30 2 * * * root /usr/local/bin/kopia snapshot create /data",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q absent de cron:\n%s", want, out)
		}
	}
	if strings.Contains(out, " true") {
		t.Fatalf("tâche désactivée rendue:\n%s", out)
	}
	// Sans politique ni tâche, seuls les en-têtes sont écrits.
	empty := renderCron(config.Default())
	if strings.Contains(empty, "snapshots-auto") || strings.Contains(empty, "\nroot ") {
		t.Fatalf("cron vide inattendu:\n%s", empty)
	}
}

func TestRenderCronSmart(t *testing.T) {
	c := config.Default()
	c.System.Smart = config.SmartConfig{Enabled: true}
	if out := renderCron(c); !strings.Contains(out, "nasctl smart-check") {
		t.Fatalf("tâche smart-check absente:\n%s", out)
	}
	c.System.Smart.Enabled = false
	if out := renderCron(c); strings.Contains(out, "smart-check") {
		t.Fatalf("tâche smart-check rendue alors que désactivée:\n%s", out)
	}
}
