package nasctl

import "testing"

const sampleGpart = `Geom name: da0
modified: false
state: OK
Providers:
1. Name: da0p1
   Mediasize: 67108864 (64M)
   rawtype: c12a7328
   label: efi
   index: 1
2. Name: da0p3
   Mediasize: 671088640 (640M)
   rawtype: 516e7cb6
   label: nasos_a
   index: 3
3. Name: da0p4
   Mediasize: 671088640 (640M)
   rawtype: 516e7cb6
   attrib: bootme
   label: nasos_b
   index: 4
Consumers:
1. Name: da0
   Mediasize: 1000000000 (954M)
`

func TestParseGpartList(t *testing.T) {
	parts := parseGpartList(sampleGpart)
	if len(parts) != 3 {
		t.Fatalf("attendu 3 partitions, obtenu %d: %+v", len(parts), parts)
	}
	var a, b gptPartition
	for _, p := range parts {
		switch p.Label {
		case "nasos_a":
			a = p
		case "nasos_b":
			b = p
		}
	}
	if a.Disk != "da0" || a.Index != 3 || a.Bootme {
		t.Fatalf("slot a mal parsé: %+v", a)
	}
	if b.Index != 4 || !b.Bootme {
		t.Fatalf("slot b mal parsé: %+v", b)
	}
}

func TestParseChecksum(t *testing.T) {
	if got := parseChecksum("abc123\n"); got != "abc123" {
		t.Fatalf("hash simple: %q", got)
	}
	if got := parseChecksum("SHA256 (foo.img) = deadbeef\n"); got != "deadbeef" {
		t.Fatalf("format sha256(1): %q", got)
	}
}
