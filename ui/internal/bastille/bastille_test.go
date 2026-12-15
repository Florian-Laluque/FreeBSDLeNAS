package bastille

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func exampleConfig(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load(filepath.Join("..", "..", "..", "config", "example.json"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRenderConfKeepsEverythingOnData(t *testing.T) {
	c := exampleConfig(t)
	m, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	if m.Prefix != "/mnt/zdata/jails/bastille" {
		t.Fatalf("prefix=%q", m.Prefix)
	}
	if m.ConfPath != "/mnt/zdata/jails/bastille/bastille.conf" {
		t.Fatalf("conf=%q", m.ConfPath)
	}
	conf := RenderConf(m)
	for _, want := range []string{
		`bastille_prefix="/mnt/zdata/jails/bastille"`,
		`bastille_logsdir="${bastille_prefix}/logs"`,
		`bastille_zfs_enable="YES"`,
		`bastille_zfs_zpool="zdata"`,
		`bastille_zfs_prefix="jails/bastille"`,
		`bastille_network_loopback="bastille0"`,
		`bastille_network_shared=""`,
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("%q absent de:\n%s", want, conf)
		}
	}
	if strings.Contains(conf, "/usr/local/etc/bastille/bastille.conf") {
		t.Fatal("la configuration ne doit pas pointer vers /usr/local")
	}
}

func TestRenderConfSharedNetwork(t *testing.T) {
	c := exampleConfig(t)
	c.Jails.Network = config.JailNetwork{Mode: "shared", Shared: "em0", Gateway: "192.168.1.1"}
	m, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	conf := RenderConf(m)
	if !strings.Contains(conf, `bastille_network_shared="em0"`) {
		t.Fatalf("interface partagée absente:\n%s", conf)
	}
	if !strings.Contains(conf, `bastille_network_loopback=""`) {
		t.Fatalf("loopback devrait être vide en mode shared:\n%s", conf)
	}
}

func TestSyncMounts(t *testing.T) {
	prefix := t.TempDir()
	jailDir := filepath.Join(prefix, "jails", "kopia")
	if err := os.MkdirAll(filepath.Join(jailDir, "root"), 0o755); err != nil {
		t.Fatal(err)
	}
	bastilleLine := "/releases/15.1 " + filepath.Join(jailDir, "root", ".bastille") + " nullfs ro 0 0"
	if err := os.WriteFile(filepath.Join(jailDir, "fstab"), []byte(bastilleLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &config.Config{Jails: config.Jails{Entries: []config.JailEntry{{
		Name: "kopia",
		Mounts: []config.JailMount{{
			Source: "/mnt/tank/data", Target: "/data", ReadOnly: true,
		}},
	}}}}
	m := &Manager{Config: c, Prefix: prefix}
	if err := m.SyncMounts(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(jailDir, "root", "data")); err != nil {
		t.Fatalf("point de montage non créé dans la jail: %v", err)
	}
	want := "/mnt/tank/data " + filepath.Join(jailDir, "root", "data") + " nullfs ro 0 0"
	got, _ := os.ReadFile(filepath.Join(jailDir, "fstab"))
	if !strings.Contains(string(got), want) || !strings.Contains(string(got), bastilleLine) {
		t.Fatalf("fstab inattendu:\n%s", got)
	}
	side, _ := os.ReadFile(filepath.Join(jailDir, "nas-mounts"))
	if !strings.Contains(string(side), want) {
		t.Fatalf("sidecar inattendu:\n%s", side)
	}

	// Changement de cible et d'options : l'ancienne ligne doit disparaître.
	c.Jails.Entries[0].Mounts = []config.JailMount{{
		Source: "/mnt/tank/data", Target: "/backup", ReadOnly: false,
	}}
	if err := m.SyncMounts(); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Join(jailDir, "fstab"))
	text := string(got)
	if strings.Contains(text, want) {
		t.Fatalf("ancien montage conservé:\n%s", text)
	}
	if !strings.Contains(text, "nullfs rw 0 0") || !strings.Contains(text, filepath.Join(jailDir, "root", "backup")) {
		t.Fatalf("nouveau montage absent:\n%s", text)
	}
	if !strings.Contains(text, bastilleLine) {
		t.Fatalf("ligne Bastille perdue:\n%s", text)
	}
}
