package tlsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureGeneratesAndReuses(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ui")
	cert, key, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{cert, key} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("fichier absent %s: %v", p, err)
		}
	}
	cert2, key2, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cert != cert2 || key != key2 {
		t.Fatal("Ensure doit réutiliser le certificat existant")
	}
}
