package web

import "testing"

func TestValidateProperty(t *testing.T) {
	good := [][2]string{
		{"compression", "lz4"},
		{"compression", "zstd-19"},
		{"compression", "gzip-9"},
		{"compression", "off"},
		{"quota", "100G"},
		{"quota", "none"},
		{"readonly", "on"},
		{"atime", "off"},
		{"mountpoint", "/mnt/tank/data"},
		{"mountpoint", "legacy"},
	}
	for _, c := range good {
		if err := validateProperty(c[0], c[1]); err != nil {
			t.Fatalf("%s=%s refusé: %v", c[0], c[1], err)
		}
	}
	bad := [][2]string{
		{"compression", "gzip-10"},
		{"compression", "bogus"},
		{"quota", "1.5T"},
		{"quota", ""},
		{"readonly", "yes"},
		{"mountpoint", "../etc"},
		{"mountpoint", "/etc"},
		{"sharenfs", "on"},
	}
	for _, c := range bad {
		if err := validateProperty(c[0], c[1]); err == nil {
			t.Fatalf("%s=%s accepté à tort", c[0], c[1])
		}
	}
}

func TestValidSizeAndBlocksize(t *testing.T) {
	for _, s := range []string{"100G", "1T", "512", "10M"} {
		if !validSize(s) {
			t.Fatalf("taille %q refusée", s)
		}
	}
	for _, s := range []string{"", "1.5T", "-1G", "1G "} {
		if validSize(s) {
			t.Fatalf("taille %q acceptée à tort", s)
		}
	}
	if !blocksizeRE.MatchString("16K") || !blocksizeRE.MatchString("512") {
		t.Fatal("blocksize valide refusé")
	}
	if blocksizeRE.MatchString("1.5M") {
		t.Fatal("blocksize invalide accepté")
	}
}
