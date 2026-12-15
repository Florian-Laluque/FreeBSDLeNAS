package web

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func withBrowseBase(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := browseBase
	browseBase = base
	t.Cleanup(func() { browseBase = old })
	return base
}

func TestResolveBrowsePath(t *testing.T) {
	base := withBrowseBase(t)
	inside := filepath.Join(base, "zdata", "data")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inside, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(base, "escape")); err != nil {
		t.Fatal(err)
	}

	got, err := resolveBrowsePath(inside)
	if err != nil || got != inside {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if got, err := resolveBrowsePath(""); err != nil || got != base {
		t.Fatalf("défaut: got=%q err=%v", got, err)
	}
	if _, err := resolveBrowsePath(inside + "/../data"); err != nil {
		t.Fatalf("normalisation: %v", err)
	}
	for _, bad := range []string{
		"/etc",
		base + "/../etc",
		filepath.Join(inside, "file.txt"),
		filepath.Join(base, "escape"),
		"relative/path",
	} {
		if _, err := resolveBrowsePath(bad); err == nil {
			t.Fatalf("%q aurait dû être refusé", bad)
		}
	}
}

func TestBrowseDirectoryDirectoriesOnly(t *testing.T) {
	base := withBrowseBase(t)
	root := filepath.Join(base, "zdata", "data")
	for _, d := range []string{"public", ".zfs", "users"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "readme.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &config.Config{}
	c.Storage.Pools = []config.Pool{{
		Name:       "zdata",
		Mountpoint: filepath.Join(base, "zdata"),
		Datasets:   []config.Dataset{{Name: "zdata/data", Mountpoint: root}},
	}}
	resp, err := browseDirectory(c, root)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Path != root || resp.Parent != filepath.Join(base, "zdata") {
		t.Fatalf("resp=%+v", resp)
	}
	if len(resp.Entries) != 2 || resp.Entries[0].Name != "public" || resp.Entries[1].Name != "users" {
		t.Fatalf("entrées=%+v", resp.Entries)
	}
	if len(resp.Roots) != 3 {
		t.Fatalf("racines=%+v", resp.Roots)
	}
}

func TestShareTemplatesIncludeDirectoryPicker(t *testing.T) {
	for _, tc := range []struct {
		name string
		data any
	}{
		{"shares_smb.html", sharesPage{
			Shares:   []smbShareView{{SMShare: config.SMShare{Name: "public", Path: "zdata/data/public"}}},
			NewShare: smbShareView{},
		}},
		{"shares_nfs.html", nfsPage{NFS: config.NFS{Exports: []config.NFSExport{{Path: "zdata/data/public", Clients: "*", Options: "rw"}}}}},
	} {
		var buf bytes.Buffer
		if err := tpl.ExecuteTemplate(&buf, tc.name, tc.data); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for _, want := range []string{"dir-picker", `class="dirpick"`, "/api/v1/files/browse"} {
			if !strings.Contains(buf.String(), want) {
				t.Fatalf("%s: %q absent", tc.name, want)
			}
		}
	}
}

func TestDeclaredMountpointsRejectOutsideBase(t *testing.T) {
	base := withBrowseBase(t)
	c := &config.Config{}
	c.Storage.Pools = []config.Pool{{
		Name:       "tank",
		Mountpoint: "/etc",
		Datasets: []config.Dataset{
			{Name: "tank/data", Mountpoint: "tank/data"},
			{Name: "tank/other", Mountpoint: filepath.Join(base, "tank", "other")},
		},
	}}
	got := declaredMountpoints(c)
	if len(got) != 2 {
		t.Fatalf("mountpoints=%v", got)
	}
	if got[0] != filepath.Join(base, "tank", "data") || got[1] != filepath.Join(base, "tank", "other") {
		t.Fatalf("mountpoints=%v", got)
	}
}
