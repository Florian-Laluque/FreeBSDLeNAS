package zfs

import "testing"

func hasCode(alerts []SmartAlert, code string) bool {
	for _, a := range alerts {
		if a.Code == code {
			return true
		}
	}
	return false
}

func TestEvaluateSmart(t *testing.T) {
	healthy := SmartDisk{Disk: "da1", Supported: true, Health: "PASSED", Temperature: 38}
	if a := EvaluateSmart(healthy, 50, 60); len(a) != 0 {
		t.Fatalf("disque sain: alertes inattendues %+v", a)
	}

	cases := []struct {
		name string
		d    SmartDisk
		code string
		sev  string
	}{
		{"santé", SmartDisk{Health: "FAILED"}, "health", "critical"},
		{"pending", SmartDisk{Attributes: SmartAttrs{Pending: 2}}, "pending", "critical"},
		{"offline", SmartDisk{Attributes: SmartAttrs{OfflineUncorrectable: 1}}, "offline_uncorrectable", "critical"},
		{"réalloués", SmartDisk{Attributes: SmartAttrs{Reallocated: 4}}, "reallocated", "warning"},
		{"crc", SmartDisk{Attributes: SmartAttrs{CRC: 3}}, "crc", "warning"},
		{"nvme média", SmartDisk{Attributes: SmartAttrs{MediaErrors: 1}}, "media_errors", "critical"},
		{"usure", SmartDisk{Attributes: SmartAttrs{PercentageUsed: 95}}, "wear", "warning"},
		{"temp warning", SmartDisk{Temperature: 52}, "temperature", "warning"},
		{"temp critique", SmartDisk{Temperature: 63}, "temperature", "critical"},
	}
	for _, c := range cases {
		alerts := EvaluateSmart(c.d, 50, 60)
		if !hasCode(alerts, c.code) {
			t.Fatalf("%s: alerte %q absente de %+v", c.name, c.code, alerts)
		}
		for _, a := range alerts {
			if a.Code == c.code && a.Severity != c.sev {
				t.Fatalf("%s: sévérité %q attendue %q", c.name, a.Severity, c.sev)
			}
		}
	}
}

func TestSmartAttrText(t *testing.T) {
	if got := SmartAttrText(SmartAttrs{}); got != "—" {
		t.Fatalf("vide: %q", got)
	}
	got := SmartAttrText(SmartAttrs{Pending: 2, Reallocated: 1})
	for _, want := range []string{"en attente 2", "réalloués 1"} {
		if !contains(got, want) {
			t.Fatalf("%q absent de %q", want, got)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
