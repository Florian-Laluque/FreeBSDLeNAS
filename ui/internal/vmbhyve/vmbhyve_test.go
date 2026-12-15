package vmbhyve

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"512M": 512 << 20, "20G": 20 << 30} {
		got, err := ParseSize(in)
		if err != nil || got != want {
			t.Fatalf("ParseSize(%q)=%d,%v attendu %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "20", "20T", "-1G", "xG"} {
		if _, err := ParseSize(bad); err == nil {
			t.Fatalf("ParseSize(%q) accepté", bad)
		}
	}
}

func TestRenderGuestConfig(t *testing.T) {
	e := config.VMEntry{Name: "web", CPUs: 4, Memory: "4G", Loader: "bhyveload"}
	out := RenderGuestConfig(e, "public", "tank/vm")
	for _, want := range []string{`loader="bhyveload"`, "cpu=4", `memory="4G"`,
		`network0_switch="public"`, `disk0_name="disk0.img"`, `uuid="`} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q absent de:\n%s", want, out)
		}
	}
	if DeterministicUUID("tank/vm/web") != DeterministicUUID("tank/vm/web") {
		t.Fatal("UUID non déterministe")
	}
	if DeterministicUUID("tank/vm/web") == DeterministicUUID("tank/vm/db") {
		t.Fatal("UUID identique pour deux VM")
	}
}

func TestSyncCreatesConfigAndDisk(t *testing.T) {
	dir := t.TempDir()
	c := &config.Config{VMs: config.VMs{Dataset: "tank/vm", Entries: []config.VMEntry{{
		Name: "web", Memory: "1G", Disk: "8M",
	}}}}
	m := &Manager{Config: c, Dataset: "tank/vm", VMDir: dir, Bin: "vm", mountCheck: func() bool { return true }}
	if err := m.Sync(); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "web", "web.conf")
	data, err := os.ReadFile(conf)
	if err != nil || !strings.Contains(string(data), `memory="1G"`) {
		t.Fatalf("config absente: %v\n%s", err, data)
	}
	st, err := os.Stat(filepath.Join(dir, "web", "disk0.img"))
	if err != nil || st.Size() != 8<<20 {
		t.Fatalf("disque: %v %v", st, err)
	}
	for _, sub := range []string{".config", ".templates", ".iso", ".img"} {
		if _, err := os.Stat(filepath.Join(dir, sub)); err != nil {
			t.Fatalf("%s manquant: %v", sub, err)
		}
	}
}

func TestNewRequiresDeclaredDataset(t *testing.T) {
	c := &config.Config{Storage: config.Storage{Pools: []config.Pool{{Name: "tank",
		Datasets: []config.Dataset{{Name: "tank/vm", Mountpoint: "/mnt/tank/vm"}}}}},
		VMs: config.VMs{Dataset: "tank/vm"}}
	m, err := New(c)
	if err != nil || m.VMDir != "/mnt/tank/vm" {
		t.Fatalf("New: %+v %v", m, err)
	}
	c.VMs.Dataset = "tank/absent"
	if _, err := New(c); err == nil {
		t.Fatal("dataset non déclaré accepté")
	}
}
