package web

import "testing"

func TestParseTemplateArgs(t *testing.T) {
	args, err := parseTemplateArgs("DOMAIN=example.com\nADMIN_EMAIL=admin@example.com\n\n# commentaire")
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 2 || args[0] != "DOMAIN=example.com" {
		t.Fatalf("args=%v", args)
	}
	if _, err := parseTemplateArgs("pas-un-argument"); err == nil {
		t.Fatal("argument sans = accepté")
	}
	if _, err := parseTemplateArgs("A=1\nA=2"); err == nil {
		t.Fatal("argument dupliqué accepté")
	}
}

func TestValidTemplatePath(t *testing.T) {
	if !validTemplatePath("www/nginx") {
		t.Fatal("template valide refusé")
	}
	for _, bad := range []string{"nginx", "../etc", "www/../etc", "www/nginx;rm"} {
		if validTemplatePath(bad) {
			t.Fatalf("%q accepté à tort", bad)
		}
	}
}
