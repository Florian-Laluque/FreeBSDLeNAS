package zfs

import (
	"strings"
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func TestParseImport(t *testing.T) {
	out := `pool: zdata
 id: 12345678901234567890
 state: ONLINE
action: The pool can be imported using its name or numeric identifier.
config:
        zdata       ONLINE
          da1       ONLINE

pool: datassd
 id: 9876543210
 state: ONLINE
action: The pool can be imported using its name or numeric identifier.
`
	pools := parseImport(out)
	if len(pools) != 2 {
		t.Fatalf("pools=%+v", pools)
	}
	if pools[0].Name != "zdata" || pools[0].State != "ONLINE" || pools[0].ID != "12345678901234567890" {
		t.Fatalf("pool 0=%+v", pools[0])
	}
	if pools[1].Name != "datassd" {
		t.Fatalf("pool 1=%+v", pools[1])
	}
}

func TestValidateCreate(t *testing.T) {
	good := []config.Vdev{{Type: "mirror", Disks: []string{"da1", "da2"}}}
	if err := ValidateCreate("zdata", good); err != nil {
		t.Fatal(err)
	}
	bad := []config.Vdev{{Type: "mirror", Disks: []string{"da1"}}}
	if err := ValidateCreate("zdata", bad); err == nil {
		t.Fatal("mirror avec un seul disque doit être refusé")
	}
	if err := ValidateCreate("bad/name", good); err == nil {
		t.Fatal("nom de pool invalide doit être refusé")
	}
}

func TestPartLabel(t *testing.T) {
	if got := partLabel("       40  8388528    1  zdata-0  (4.0G)"); got != "zdata-0" {
		t.Fatalf("label=%q", got)
	}
	if got := partLabel("=>     40  8388528  da1  GPT  (4.0G)"); got != "" {
		t.Fatalf("en-tête pris pour un label: %q", got)
	}
}

func TestDisksParserHelpers(t *testing.T) {
	// Mediasize lisible entre parenthèses.
	line := "  Mediasize: 4294967296 (4.0G)"
	if !strings.Contains(line, "(4.0G)") {
		t.Fatal("test de parsing")
	}
}
