package web

import (
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func TestParseNetwork(t *testing.T) {
	v := values{map[string]any{
		"interface": "vtnet0", "ipv4_mode": "static", "ipv4": "192.168.1.10/24",
		"gateway": "192.168.1.1", "ipv6_mode": "static", "ipv6": "2001:db8::10/64",
		"ipv6_gateway": "2001:db8::1", "dns": "1.1.1.1, 2001:4860:4860::8888",
	}}
	n := parseNetwork(v, config.Network{})
	if n.Interface != "vtnet0" || n.EffectiveIPv4Mode() != "static" || n.EffectiveIPv6Mode() != "static" {
		t.Fatalf("network=%+v", n)
	}
	if len(n.DNS) != 2 || n.DNS[0] != "1.1.1.1" || n.DNS[1] != "2001:4860:4860::8888" {
		t.Fatalf("dns=%v", n.DNS)
	}
}

func TestParseNetworkJSONArrayDNS(t *testing.T) {
	v := values{map[string]any{
		"interface": "vtnet0", "ipv4_mode": "dhcp", "ipv6_mode": "slaac",
		"dns": []any{"192.168.1.1", "2001:4860:4860::8888"},
	}}
	n := parseNetwork(v, config.Network{})
	if len(n.DNS) != 2 || n.DNS[0] != "192.168.1.1" || n.DNS[1] != "2001:4860:4860::8888" {
		t.Fatalf("dns JSON=%v", n.DNS)
	}
}
