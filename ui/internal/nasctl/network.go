package nasctl

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func NetworkApply(cfgPath string) error {
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	return applyNetwork(c)
}

func netRun(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func ifaceHasInet(iface string) bool {
	out, _ := netRun("ifconfig", iface)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "inet ") {
			return true
		}
	}
	return false
}

func skipAutoIface(iface string) bool {
	for _, prefix := range []string{"lo", "plip", "pflog", "tap", "vmx", "enc", "pfsync", "ipfw"} {
		if strings.HasPrefix(iface, prefix) {
			return true
		}
	}
	return false
}

func writeResolv(n config.Network, domain string) error {
	if len(n.DNS) == 0 {
		// Laisser dhclient/rtsold gérer le résolveur en mode automatique.
		return nil
	}
	var b strings.Builder
	b.WriteString("# Généré par nasctl network-apply — ne pas éditer à la main.\n")
	for _, dns := range n.DNS {
		fmt.Fprintf(&b, "nameserver %s\n", strings.TrimSpace(dns))
	}
	if domain != "" {
		fmt.Fprintf(&b, "search %s\n", domain)
	}
	tmp := "/etc/resolv.conf.nas-tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("écriture %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, "/etc/resolv.conf"); err != nil {
		return fmt.Errorf("rename resolv.conf: %w", err)
	}
	return nil
}

func setDefaultRoute(v6 bool, gateway string) error {
	family := ""
	if v6 {
		family = "-inet6"
	}
	args := []string{"-n", "change"}
	if family != "" {
		args = append(args, family)
	}
	args = append(args, "default", gateway)
	if out, err := netRun("route", args...); err == nil {
		return nil
	} else {
		argsAdd := []string{"-n", "add"}
		if family != "" {
			argsAdd = append(argsAdd, family)
		}
		argsAdd = append(argsAdd, "default", gateway)
		if out2, err2 := netRun("route", argsAdd...); err2 != nil {
			return fmt.Errorf("route default %s: %s / %s: %w", gateway, out, out2, err2)
		}
	}
	return nil
}

func applyNetwork(c *config.Config) error {
	n := c.Network
	iface := n.Interface
	ipv4Mode := n.EffectiveIPv4Mode()
	ipv6Mode := n.EffectiveIPv6Mode()

	if iface == "" {
		// Premier démarrage : DHCP sur les interfaces sans adresse.
		ifaces, _ := netRun("ifconfig", "-l")
		for _, name := range strings.Fields(ifaces) {
			if skipAutoIface(name) || ifaceHasInet(name) {
				continue
			}
			_, _ = netRun("dhclient", name)
		}
		if err := reloadPF(); err != nil {
			return err
		}
		return writeResolv(n, c.System.Domain)
	}

	// Une interface fraîchement configurée peut être down ; ifconfig up est
	// sans effet si elle est déjà up.
	_, _ = netRun("ifconfig", iface, "up")

	switch ipv4Mode {
	case "dhcp":
		if !ifaceHasInet(iface) {
			if out, err := netRun("dhclient", iface); err != nil {
				return fmt.Errorf("dhclient %s: %s: %w", iface, out, err)
			}
		}
	case "static":
		if out, err := netRun("ifconfig", iface, "inet", n.IPv4); err != nil {
			return fmt.Errorf("ifconfig %s inet %s: %s: %w", iface, n.IPv4, out, err)
		}
		if n.Gateway != "" {
			if err := setDefaultRoute(false, n.Gateway); err != nil {
				return err
			}
		}
	case "none":
	}

	switch ipv6Mode {
	case "off":
		// Couper proprement IPv6 : arrêter rtsold, retirer accept_rtadv et les
		// adresses globales configurées sur l'interface de gestion.
		_, _ = netRun("service", "rtsold", "onestop")
		_, _ = netRun("ifconfig", iface, "inet6", "-accept_rtadv")
		removeGlobalIPv6(iface)
	case "slaac":
		if out, err := netRun("ifconfig", iface, "inet6", "accept_rtadv"); err != nil {
			return fmt.Errorf("ifconfig %s inet6 accept_rtadv: %s: %w", iface, out, err)
		}
		// rtsold envoie les router solicitations. On ignore « déjà lancé ».
		_, _ = netRun("service", "rtsold", "onestart")
	case "static":
		// Pas de SLAAC en statique : on désactive accept_rtadv et rtsold.
		_, _ = netRun("service", "rtsold", "onestop")
		_, _ = netRun("ifconfig", iface, "inet6", "-accept_rtadv")
		if out, err := netRun("ifconfig", iface, "inet6", n.IPv6); err != nil {
			return fmt.Errorf("ifconfig %s inet6 %s: %s: %w", iface, n.IPv6, out, err)
		}
		if n.IPv6Gateway != "" {
			if err := setDefaultRoute(true, n.IPv6Gateway); err != nil {
				return err
			}
		}
	}

	if err := reloadPF(); err != nil {
		return err
	}
	return writeResolv(n, c.System.Domain)
}

// removeGlobalIPv6 retire les adresses IPv6 globales de l'interface, en
// conservant le link-local et ::1. Utilisé quand IPv6 passe à off.
func removeGlobalIPv6(iface string) {
	out, err := netRun("ifconfig", iface)
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "inet6" {
			continue
		}
		addr := fields[1]
		if strings.HasPrefix(addr, "fe80:") || addr == "::1" || strings.HasPrefix(addr, "::1/") {
			continue
		}
		_, _ = netRun("ifconfig", iface, "inet6", addr, "delete")
	}
}

// reloadPF recharge /etc/pf.conf si pf est disponible. L'appliance utilise
// pf « block in all » : sans ce rechargement, un port ajouté par pf_extra ne
// serait ouvert qu'au prochain boot.
func reloadPF() error {
	if _, err := os.Stat("/dev/pf"); err != nil {
		return nil
	}
	out, err := netRun("/sbin/pfctl", "-e", "-f", "/etc/pf.conf")
	if err != nil && !strings.Contains(strings.ToLower(out), "already enabled") {
		return fmt.Errorf("pfctl -e -f /etc/pf.conf: %s: %w", out, err)
	}
	return nil
}
