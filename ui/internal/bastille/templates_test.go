package bastille

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultCatalog(t *testing.T) {
	if len(DefaultCatalog) < 50 {
		t.Fatalf("catalogue trop court: %d", len(DefaultCatalog))
	}
	foundNextcloud := false
	foundGarage := false
	for _, tpl := range DefaultCatalog {
		if tpl.Name == "www/nextcloud" {
			foundNextcloud = true
		}
		if tpl.Name == "www/garage" {
			foundGarage = true
		}
	}
	if !foundNextcloud {
		t.Fatal("www/nextcloud absent du catalogue")
	}
	if !foundGarage {
		t.Fatal("www/garage absent du catalogue")
	}
}

func TestInstalledTemplates(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "templates", "www", "nginx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Bastillefile"), []byte("PKG nginx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Prefix: root}
	got := m.InstalledTemplates()
	if len(got) != 1 || got[0] != "www/nginx" {
		t.Fatalf("installed=%v", got)
	}
	if !m.TemplateAvailable("www/nginx") {
		t.Fatal("template installé non détecté")
	}
	if m.TemplateAvailable("../etc") {
		t.Fatal("traversée de chemin acceptée")
	}
}

func TestBuiltinGarageTemplate(t *testing.T) {
	if !IsBuiltinTemplate("www/garage") {
		t.Fatal("www/garage doit être un template embarqué")
	}
	if IsBuiltinTemplate("www/minio") {
		t.Fatal("www/minio ne doit pas être embarqué")
	}
	root := t.TempDir()
	m := &Manager{Prefix: root}
	if err := m.EnsureBuiltinTemplate("www/garage"); err != nil {
		t.Fatal(err)
	}
	if !m.TemplateAvailable("www/garage") {
		t.Fatal("template Garage non matérialisé")
	}
	bastillefile, err := os.ReadFile(filepath.Join(root, "templates", "www", "garage", "Bastillefile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bastillefile), "PKG garage") {
		t.Fatalf("Bastillefile inattendu:\n%s", bastillefile)
	}
	setup, err := os.ReadFile(filepath.Join(root, "templates", "www", "garage",
		"usr", "local", "share", "garage", "setup.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"layout assign", "key create default", ".nas-s3-credentials"} {
		if !strings.Contains(string(setup), want) {
			t.Fatalf("%q absent du script:\n%s", want, setup)
		}
	}
	// Idempotent.
	if err := m.EnsureBuiltinTemplate("www/garage"); err != nil {
		t.Fatal(err)
	}
	if err := m.EnsureBuiltinTemplate("www/minio"); err == nil {
		t.Fatal("template non embarqué accepté")
	}
}

func TestTemplatePathValidation(t *testing.T) {
	for _, name := range []string{"www/nginx", "databases/mariadb-server"} {
		if !isTemplatePath(name) {
			t.Fatalf("%q refusé", name)
		}
	}
	for _, name := range []string{"", "nginx", "../etc", "www/../etc", "www/nginx;rm"} {
		if isTemplatePath(name) {
			t.Fatalf("%q accepté à tort", name)
		}
	}
}
