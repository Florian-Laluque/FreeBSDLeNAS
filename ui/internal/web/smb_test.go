package web

import (
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func TestParseSMBShareDefaultsAndOptions(t *testing.T) {
	v := values{map[string]any{
		"name": "Public", "path": "tank/data/public", "comment": "Partage public",
		"readonly": "on", "browseable": "0", "available": "1",
		"guest_ok": "on", "guest_only": "on", "access_based_share_enum": "on",
		"valid_users": "alice,bob", "max_connections": "5",
		"create_mask": "0744", "directory_mask": "0755",
		"zfs_acl": "on", "recycle": "on", "recycle_repository": ".recycle",
		"apple": "on", "time_machine": "on", "time_machine_max_size": "1T",
		"shadow_copy": "on", "shadow_format": "auto-%Y-%m-%d-%H%M",
	}}
	s, err := parseSMBShare(v, config.SMShare{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "Public" || s.Path != "tank/data/public" || !s.Readonly {
		t.Fatalf("share=%+v", s)
	}
	if s.IsBrowseable() {
		t.Fatal("browseable=0 doit donner false")
	}
	if !s.IsAvailable() {
		t.Fatal("available=1 doit donner true")
	}
	if !s.GuestOK || !s.GuestOnly || !s.ZFSACL || !s.Recycle || !s.TimeMachine || !s.ShadowCopy {
		t.Fatalf("options perdues: %+v", s)
	}
	if s.MaxConnections != 5 || s.TimeMachineMaxSize != "1T" {
		t.Fatalf("valeurs numériques/taille: %+v", s)
	}
}

func TestParseSMBShareKeepsOmittedPointerDefaults(t *testing.T) {
	base := config.SMShare{Name: "public", Path: "tank/data/public"}
	s, err := parseSMBShare(values{map[string]any{"comment": "x"}}, base)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "public" || s.Path != "tank/data/public" {
		t.Fatalf("les valeurs de base doivent être conservées: %+v", s)
	}
	if !s.IsBrowseable() || !s.IsAvailable() {
		t.Fatal("les défauts yes doivent s'appliquer")
	}
}

func TestParseSMBGlobal(t *testing.T) {
	v := values{map[string]any{
		"enable": "on", "workgroup": "WORKGROUP", "netbios_name": "NAS-TEST",
		"server_string": "NAS", "local_master": "on", "time_server": "on",
		"wins_support": "on", "interfaces": "em0, em1", "bind_interfaces_only": "on",
		"min_protocol": "SMB2_10", "max_protocol": "SMB3_11",
		"unix_extensions": "0", "ea_support": "on", "store_dos_attributes": "on",
		"log_level": "2", "map_to_guest": "Bad User", "hosts_allow": "192.168.1.0/24",
	}}
	g, err := parseSMBGlobal(v, config.SMB{})
	if err != nil {
		t.Fatal(err)
	}
	if !g.Enable || g.NetBIOSName != "NAS-TEST" || !g.LocalMaster || !g.TimeServer {
		t.Fatalf("global=%+v", g)
	}
	if len(g.Interfaces) != 2 || g.Interfaces[0] != "em0" || g.Interfaces[1] != "em1" {
		t.Fatalf("interfaces=%v", g.Interfaces)
	}
	if g.UnixExtensions == nil || *g.UnixExtensions {
		t.Fatal("unix_extensions=0 doit donner false")
	}
	if g.LogLevel != 2 || g.MapToGuest != "Bad User" {
		t.Fatalf("global=%+v", g)
	}
}

func TestSMBShareUpdateRejectsDuplicateCaseInsensitive(t *testing.T) {
	c := config.Default()
	if err := addSMBShareFull(c, config.SMShare{Name: "Public", Path: "tank/data/public"}); err != nil {
		t.Fatal(err)
	}
	if err := addSMBShareFull(c, config.SMShare{Name: "other", Path: "tank/data/other"}); err != nil {
		t.Fatal(err)
	}
	err := updateSMBShare(c, "other", config.SMShare{Name: "public", Path: "tank/data/other"})
	if err == nil {
		t.Fatal("un doublon insensible à la casse doit être refusé")
	}
	if err := updateSMBShare(c, "PUBLIC", config.SMShare{Name: "Public2", Path: "tank/data/public"}); err != nil {
		t.Fatal(err)
	}
	if c.Services.SMB.Shares[0].Name != "Public2" {
		t.Fatalf("partage non renommé: %+v", c.Services.SMB.Shares)
	}
}
