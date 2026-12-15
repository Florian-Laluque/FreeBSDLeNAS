// Package nasctl — sous-commandes apply-config et cfg-write du binaire unique.
package nasctl

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/bastille"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/vmbhyve"
)

const generated = "# Généré par nasctl apply-config — ne pas éditer à la main.\n"

// ApplyConfig lit config.json et régénère les fichiers de service dans le
// rootfs en RAM. --root ne sert qu'aux tests hors de l'appliance.
func ApplyConfig(args []string, cfgPath string) error {
	root := "/"
	for i := 0; i < len(args); i++ {
		if args[i] == "--root" && i+1 < len(args) {
			root = args[i+1]
			i++
		}
	}

	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	if err := config.Validate(c); err != nil {
		return err
	}

	files := map[string]string{
		"etc/rc.conf.d/nas":               renderRcConf(c),
		"etc/nas-zfs.conf":                renderZfs(c),
		"etc/cron.d/nas":                  renderCron(c),
		"etc/smartd.conf":                 renderSmartd(c),
		"etc/exports":                     renderExports(c),
		"etc/ctl.conf":                    renderCTL(c),
		"etc/pf.conf":                     renderPF(c),
		"usr/local/etc/smb4.conf":         renderSMB(c),
		"etc/ssh/sshd_config":             renderSSH(c),
		"usr/local/etc/nas-accounts.conf": renderAccounts(c),
	}
	// DNS vide = laisser dhclient/rtsold gérer /etc/resolv.conf. Ne pas écrire
	// un fichier sans nameserver qui écraserait le résolveur DHCP.
	if len(c.Network.DNS) > 0 {
		files["etc/resolv.conf"] = renderResolv(c)
	}

	for rel, data := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("création répertoire %s: %w", path, err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			return fmt.Errorf("écriture %s: %w", path, err)
		}
	}
	if root == "/" {
		// Le root est en RAM : /etc/rc.conf.d/nas est régénéré après que rc a
		// lu rc.conf, donc ses drapeaux ne sont pas pris en compte au boot (les
		// services sont démarrés explicitement par nas-config, décision 29).
		// Le hostname, lui, doit être appliqué immédiatement pour rester
		// cohérent avec config.json et avec l'UI.
		if out, err := exec.Command("/bin/hostname", fqdn(c)).CombinedOutput(); err != nil {
			return fmt.Errorf("application du hostname: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		// pf.conf vient d'être réécrit : sans rechargement, activer SMB, NFS
		// ou iSCSI depuis l'UI laisserait les ports fermés jusqu'au reboot.
		// -e couvre aussi le premier démarrage (pf déjà activé = simple
		// message). En cas d'échec, on le remonte : mieux vaut une erreur
		// visible qu'un partage silencieusement inaccessible.
		if out, err := exec.Command("/sbin/pfctl", "-e", "-f", filepath.Join(root, "etc/pf.conf")).CombinedOutput(); err != nil {
			text := strings.ToLower(string(out))
			// pfctl -e renvoie 1 quand pf est déjà actif, après avoir chargé
			// les règles : ce n'est pas une erreur.
			if !strings.Contains(text, "already enabled") {
				return fmt.Errorf("rechargement pf: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}
	// ctld refuse une configuration lisible par tout le monde.
	if err := os.Chmod(filepath.Join(root, "etc/ctl.conf"), 0o600); err != nil {
		return fmt.Errorf("chmod ctl.conf: %w", err)
	}
	// Au runtime, le pool data est monté : synchroniser bastille.conf. Au boot,
	// nas_zfs n'a pas encore monté les datasets ; l'échec est ignoré et
	// nas_bastille fera le sync après le montage.
	if m, err := bastille.New(c); err == nil {
		_ = m.Sync()
	}
	// Au boot, apply-config tourne avant nas_zfs : vmbhyve.Sync échoue
	// proprement si le dataset n'est pas monté, et nas-config relance
	// `nasctl vms-sync` après l'import des pools.
	if m, err := vmbhyve.New(c); err == nil {
		_ = m.Sync()
	}
	return nil
}

// fqdn compose le nom d'hôte complet. Le domaine est optionnel : sans lui,
// on ne veut pas d'un « nas. » avec un point final.
func fqdn(c *config.Config) string {
	if c.System.Domain == "" {
		return c.System.Hostname
	}
	return c.System.Hostname + "." + c.System.Domain
}

func boolYN(v bool) string {
	if v {
		return "YES"
	}
	return "NO"
}

func boolLower(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// hostPath : les chemins de config.json sont des dataset paths ; sur l'hôte
// ils sont montés sous /mnt.
func hostPath(p string) string {
	if strings.HasPrefix(p, "/") {
		return p
	}
	return "/mnt/" + p
}

func renderRcConf(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	fmt.Fprintf(&b, "hostname=%q\n", fqdn(c))
	fmt.Fprintf(&b, "sshd_enable=%q\n", boolYN(c.Services.SSH.Enable))
	fmt.Fprintf(&b, "nfs_server_enable=%q\n", boolYN(c.Services.NFS.Enable))
	fmt.Fprintf(&b, "mountd_enable=%q\n", boolYN(c.Services.NFS.Enable))
	// mountd écoute par défaut sur un port dynamique, impossible à ouvrir
	// dans pf. On le fixe sur 875 (règle pf correspondante).
	fmt.Fprintf(&b, "mountd_flags=%q\n", "-p 875")
	fmt.Fprintf(&b, "samba_server_enable=%q\n", boolYN(c.Services.SMB.Enable))
	fmt.Fprintf(&b, "smartd_enable=%q\n", boolYN(c.System.Smart.Smartd))
	b.WriteString("smartd_config=\"/etc/smartd.conf\"\n")
	fmt.Fprintf(&b, "ctld_enable=%q\n", boolYN(c.Services.ISCSI.Enable))
	if c.VMs.Enable && c.VMs.Dataset != "" {
		b.WriteString("vm_enable=\"YES\"\n")
		fmt.Fprintf(&b, "vm_dir=%q\n", "zfs:"+c.VMs.Dataset)
		var autostart []string
		for _, e := range c.VMs.Entries {
			if e.Autostart {
				autostart = append(autostart, e.Name)
			}
		}
		fmt.Fprintf(&b, "vm_list=%q\n", strings.Join(autostart, " "))
	}
	ipv4Mode := c.Network.EffectiveIPv4Mode()
	ipv6Mode := c.Network.EffectiveIPv6Mode()
	if c.Network.Interface == "" {
		// Premier démarrage : DHCP sur toutes les interfaces sans config
		// explicite (rc.conf FreeBSD : ifconfig_DEFAULT).
		fmt.Fprintln(&b, `ifconfig_DEFAULT="DHCP"`)
	} else {
		fmt.Fprintf(&b, "nas_iface=%q\n", c.Network.Interface)
		fmt.Fprintf(&b, "nas_ipv4=%q\n", c.Network.IPv4)
		switch ipv4Mode {
		case "dhcp":
			fmt.Fprintf(&b, "ifconfig_%s=\"DHCP\"\n", c.Network.Interface)
		case "static":
			fmt.Fprintf(&b, "ifconfig_%s=\"inet %s\"\n", c.Network.Interface, c.Network.IPv4)
		}
		switch ipv6Mode {
		case "slaac":
			fmt.Fprintf(&b, "ifconfig_%s_ipv6=\"inet6 accept_rtadv\"\n", c.Network.Interface)
			b.WriteString("rtsold_enable=\"YES\"\n")
			fmt.Fprintf(&b, "rtsold_flags=%q\n", c.Network.Interface)
		case "static":
			fmt.Fprintf(&b, "ifconfig_%s_ipv6=\"inet6 %s\"\n", c.Network.Interface, c.Network.IPv6)
		}
		if ipv6Mode != "off" {
			b.WriteString("ipv6_activate_all_interfaces=\"YES\"\n")
		}
	}
	if c.Network.Gateway != "" && ipv4Mode != "none" {
		fmt.Fprintf(&b, "defaultrouter=%q\n", c.Network.Gateway)
	}
	if c.Network.IPv6Gateway != "" && ipv6Mode == "static" {
		fmt.Fprintf(&b, "ipv6_defaultrouter=%q\n", c.Network.IPv6Gateway)
	}
	// Aucun pool ZFS n'est importé tant que l'admin ne l'a pas déclaré.
	fmt.Fprintf(&b, "zfs_enable=%q\n", boolYN(c.Storage.HasPools()))
	fmt.Fprintf(&b, "nas_zfs_enable=%q\n", boolYN(c.Storage.HasPools()))
	if len(c.Storage.Pools) > 0 {
		names := make([]string, 0, len(c.Storage.Pools))
		for _, p := range c.Storage.Pools {
			names = append(names, p.Name)
		}
		fmt.Fprintf(&b, "nas_zfs_pools=%q\n", strings.Join(names, " "))
	} else if c.Storage.Pool != "" {
		fmt.Fprintf(&b, "nas_zfs_pools=%q\n", c.Storage.Pool)
	}
	fmt.Fprintf(&b, "nas_bastille_enable=%q\n", boolYN(c.Jails.Enable))
	if prefix, ok := c.Jails.BastillePrefix(c.Storage); ok {
		fmt.Fprintf(&b, "bastille_prefix=%q\n", prefix)
		fmt.Fprintf(&b, "bastille_conf=%q\n", prefix+"/bastille.conf")
	}
	if ds, ok := c.Jails.ZFSDataset(c.Storage); ok {
		fmt.Fprintf(&b, "bastille_zfs_dataset=%q\n", ds)
	}
	// Les bibliothèques Samba sont dans /usr/local/lib/samba4.
	fmt.Fprintln(&b, `ldconfig_paths="/usr/lib/compat /usr/local/lib /usr/local/lib/compat/pkg /usr/local/lib/samba4"`)
	return b.String()
}

// renderZfs décrit les pools et datasets à importer/monter au boot. Le futur
// script /etc/rc.d/nas_zfs consommera ce fichier (décision 35).
func renderZfs(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	for _, p := range c.Storage.Pools {
		fmt.Fprintf(&b, "pool %s\n", p.Name)
		for _, d := range p.Datasets {
			// Le dataset de logs est monté sur /var/log par la ligne
			// logdataset ; l'émettre aussi comme dataset le monterait deux
			// fois (et /var/log resterait sur le mountpoint /mnt).
			if c.Storage.LogDataset != "" && d.Name == c.Storage.LogDataset {
				continue
			}
			mp := d.Mountpoint
			if mp == "" {
				mp = "/mnt/" + d.Name
			}
			fmt.Fprintf(&b, "dataset %s %s\n", d.Name, mp)
		}
	}
	if c.Storage.Pool != "" && len(c.Storage.Pools) == 0 {
		fmt.Fprintf(&b, "pool %s\n", c.Storage.Pool)
	}
	if c.Storage.LogDataset != "" {
		fmt.Fprintf(&b, "logdataset %s /var/log\n", c.Storage.LogDataset)
	}
	return b.String()
}

// renderSmartd génère /usr/local/etc/smartd.conf. Toutes les alertes smartd
// passent par nas-smartd-alert, qui les journalise et les pousse au webhook.
func renderSmartd(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	if !c.System.Smart.Smartd {
		return b.String()
	}
	fmt.Fprintf(&b, "DEVICESCAN -a -o on -S on -n standby,q -W 4,%d,%d -s %s -m root -M exec /usr/local/sbin/nas-smartd-alert\n",
		c.System.Smart.EffectiveWarningTemp(), c.System.Smart.EffectiveCriticalTemp(), c.System.Smart.EffectiveSelfTest())
	return b.String()
}

// renderCron génère /etc/cron.d/nas : les tâches déclarées dans
// system.cron, plus le ramasse-miettes de snapshots automatiques dès qu'un
// dataset a une politique active.
func renderCron(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	b.WriteString("SHELL=/bin/sh\n")
	b.WriteString("PATH=/etc:/bin:/sbin:/usr/bin:/usr/sbin:/usr/local/bin:/usr/local/sbin\n")
	b.WriteString("MAILTO=\"\"\n")
	autosnap := false
	for _, p := range c.Storage.Pools {
		for _, d := range p.Datasets {
			if d.Snapshot.Enabled {
				autosnap = true
			}
		}
	}
	if autosnap {
		b.WriteString("23 * * * * root /usr/local/bin/nasctl snapshots-auto >/dev/null 2>&1\n")
	}
	if c.System.Smart.Enabled {
		b.WriteString("41 * * * * root /usr/local/bin/nasctl smart-check >/dev/null 2>&1\n")
	}
	for _, job := range c.System.Cron {
		if !job.Enabled {
			continue
		}
		user := job.User
		if user == "" {
			user = "root"
		}
		fmt.Fprintf(&b, "%s %s %s\n", job.Schedule, user, job.Command)
	}
	return b.String()
}

func renderResolv(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	for _, dns := range c.Network.DNS {
		fmt.Fprintf(&b, "nameserver %s\n", dns)
	}
	if c.System.Domain != "" {
		fmt.Fprintf(&b, "search %s\n", c.System.Domain)
	}
	return b.String()
}

func renderExports(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	if c.Services.NFS.Enable {
		for _, e := range c.Services.NFS.Exports {
			line := hostPath(e.Path)
			// FreeBSD mountd ne comprend pas « 192.168.1.0/24 » dans
			// /etc/exports : il faut la forme -network/-mask. Les autres
			// clients (hôtes, netgroups, IPv6) sont passés tels quels.
			if opts := strings.TrimSpace(e.Options); opts != "" {
				line += " -" + strings.TrimPrefix(opts, "-")
			}
			if clients := exportClients(e.Clients); clients != "" {
				line += " " + clients
			}
			fmt.Fprintln(&b, line)
		}
	}
	return b.String()
}

// exportClients traduit les réseaux IPv4 CIDR en options -network/-mask.
func exportClients(clients string) string {
	var out []string
	for _, tok := range strings.Fields(clients) {
		ip, ipnet, err := net.ParseCIDR(tok)
		if err == nil && ip.To4() != nil {
			m := ipnet.Mask
			if len(m) == net.IPv4len {
				out = append(out,
					"-network", ipnet.IP.String(),
					"-mask", net.IP(m).String())
				continue
			}
		}
		out = append(out, tok)
	}
	return strings.Join(out, " ")
}

func renderCTL(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	if !c.Services.ISCSI.Enable {
		return b.String()
	}
	b.WriteString("portal-group pg0 {\n\tdiscovery-auth-group no-authentication\n\tlisten 0.0.0.0:3260\n}\n")
	for _, t := range c.Services.ISCSI.Targets {
		fmt.Fprintf(&b, "target %s {\n\tauth-group no-authentication\n\tportal-group pg0\n\tlun 0 {\n\t\tpath /dev/zvol/%s\n\t}\n}\n", t.Name, t.Zvol)
	}
	return b.String()
}

func renderPF(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	b.WriteString("set skip on lo0\nblock in all\npass out all keep state\n")
	if c.Network.EffectiveIPv6Mode() != "off" {
		// ICMPv6 est indispensable à la découverte de voisins et aux route
		// advertisements (SLAAC). Sans cette règle, IPv6 ne fonctionne pas
		// derrière un firewall « block in all ».
		b.WriteString("pass in inet6 proto icmp6 all\n")
	}
	if c.Services.SSH.Enable {
		b.WriteString("pass in proto tcp to port 22\n")
	}
	if c.Services.SMB.Enable {
		b.WriteString("pass in proto tcp to port { 139 445 }\n")
	}
	if c.Services.NFS.Enable {
		// NFSv3 : rpcbind et nfsd en TCP/UDP, mountd fixé sur 875 (voir
		// mountd_flags) pour rester couvert par pf, rquotad en UDP.
		b.WriteString("pass in proto { tcp udp } to port { 111 2049 }\n")
		b.WriteString("pass in proto { tcp udp } to port 875\n")
	}
	if c.Services.ISCSI.Enable {
		b.WriteString("pass in proto tcp to port 3260\n")
	}
	if c.Services.UI.Enable {
		fmt.Fprintf(&b, "pass in proto tcp to port %d\n", c.Services.UI.Port)
	}
	if extra := strings.TrimSpace(c.Network.PFExtra); extra != "" {
		b.WriteString("\n# Règles pf supplémentaires (network.pf_extra)\n")
		b.WriteString(extra)
		if !strings.HasSuffix(extra, "\n") {
			b.WriteString("\n")
		}
	}
	// TODO(phase 3): mountd utilise un port dynamique ; le fixer via
	// nfs_server_flags="-p <port>" et l'ouvrir ici quand le service sera câblé.
	return b.String()
}

func smbValue(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func smbNetBIOS(c *config.Config) string {
	if strings.TrimSpace(c.Services.SMB.NetBIOSName) != "" {
		return strings.TrimSpace(c.Services.SMB.NetBIOSName)
	}
	name := strings.ToUpper(c.System.Hostname)
	if len(name) > 15 {
		name = name[:15]
	}
	if name == "" {
		return "NAS"
	}
	return name
}

func writeSMBExtra(b *strings.Builder, extra string) {
	for _, line := range strings.Split(extra, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.ContainsAny(line, "[]") {
			continue
		}
		fmt.Fprintf(b, "\t%s\n", line)
	}
}

func renderSMB(c *config.Config) string {
	s := c.Services.SMB
	var b strings.Builder
	b.WriteString(generated)
	b.WriteString("[global]\n")
	fmt.Fprintf(&b, "\tworkgroup = %s\n", smbValue(s.Workgroup, "WORKGROUP"))
	fmt.Fprintf(&b, "\tnetbios name = %s\n", smbNetBIOS(c))
	fmt.Fprintf(&b, "\tserver string = %s\n", smbValue(s.ServerString, "FreeBSDLeNAS"))
	b.WriteString("\tserver role = standalone server\n")
	b.WriteString("\tsecurity = user\n")
	b.WriteString("\t# Authentification locale uniquement (comptes système), pas d'AD/LDAP.\n")
	b.WriteString("\tprivate dir = /var/db/samba4/private\n")
	b.WriteString("\tpassdb backend = tdbsam:/var/db/samba4/private/passdb.tdb\n")
	if c.Accounts.Group != "" {
		fmt.Fprintf(&b, "\tforce group = %s\n", c.Accounts.Group)
	}
	fmt.Fprintf(&b, "\tmap to guest = %s\n", smbValue(s.MapToGuest, "Never"))
	fmt.Fprintf(&b, "\tguest account = %s\n", smbValue(s.GuestAccount, "nobody"))
	if s.LocalMaster {
		b.WriteString("\tlocal master = yes\n")
	}
	if s.DomainMaster {
		b.WriteString("\tdomain master = yes\n")
	}
	if s.PreferredMaster {
		b.WriteString("\tpreferred master = yes\n")
	}
	if s.TimeServer {
		b.WriteString("\ttime server = yes\n")
	}
	if s.WINSSupport {
		b.WriteString("\twins support = yes\n")
	}
	if s.WINSServer != "" {
		fmt.Fprintf(&b, "\twins server = %s\n", s.WINSServer)
	}
	if len(s.Interfaces) > 0 {
		fmt.Fprintf(&b, "\tinterfaces = %s\n", strings.Join(s.Interfaces, " "))
	}
	if s.BindInterfaces {
		b.WriteString("\tbind interfaces only = yes\n")
	}
	fmt.Fprintf(&b, "\tserver min protocol = %s\n", smbValue(s.MinProtocol, "SMB2_02"))
	fmt.Fprintf(&b, "\tserver max protocol = %s\n", smbValue(s.MaxProtocol, "SMB3_11"))
	fmt.Fprintf(&b, "\tunix charset = %s\n", smbValue(s.UnixCharset, "UTF-8"))
	fmt.Fprintf(&b, "\tdos charset = %s\n", smbValue(s.DOSCharset, "CP850"))
	if s.LogLevel > 0 {
		fmt.Fprintf(&b, "\tlog level = %d\n", s.LogLevel)
	}
	fmt.Fprintf(&b, "\tunix extensions = %s\n", boolLower(s.UnixExtensionsEnabled()))
	b.WriteString("\tnt acl support = yes\n")
	if s.EASupport {
		b.WriteString("\tea support = yes\n")
	}
	if s.StoreDOSAttrs {
		b.WriteString("\tstore dos attributes = yes\n")
	}
	if s.NullPasswords {
		b.WriteString("\tnull passwords = yes\n")
	}
	if s.HostsAllow != "" {
		fmt.Fprintf(&b, "\thosts allow = %s\n", s.HostsAllow)
	}
	if s.HostsDeny != "" {
		fmt.Fprintf(&b, "\thosts deny = %s\n", s.HostsDeny)
	}
	// Pas d'impression : l'hôte ne partage pas d'imprimantes (les services
	// d'impression sont hors périmètre).
	b.WriteString("\tload printers = no\n\tprinting = bsd\n\tprintcap name = /dev/null\n\tdisable spoolss = yes\n")
	writeSMBExtra(&b, s.Extra)

	for _, share := range s.Shares {
		fmt.Fprintf(&b, "\n[%s]\n", share.Name)
		if share.Comment != "" {
			fmt.Fprintf(&b, "\tcomment = %s\n", share.Comment)
		}
		fmt.Fprintf(&b, "\tpath = %s\n", hostPath(share.Path))
		fmt.Fprintf(&b, "\tbrowseable = %s\n", boolLower(share.IsBrowseable()))
		fmt.Fprintf(&b, "\tavailable = %s\n", boolLower(share.IsAvailable()))
		fmt.Fprintf(&b, "\tread only = %s\n", boolLower(share.Readonly))
		if share.GuestOK {
			b.WriteString("\tguest ok = yes\n")
		}
		if share.GuestOnly {
			b.WriteString("\tguest only = yes\n")
		}
		if share.AccessBased {
			b.WriteString("\taccess based share enum = yes\n")
		}
		for _, opt := range []struct{ key, value string }{
			{"valid users", share.ValidUsers},
			{"invalid users", share.InvalidUsers},
			{"read list", share.ReadList},
			{"write list", share.WriteList},
			{"admin users", share.AdminUsers},
			{"hosts allow", share.HostsAllow},
			{"hosts deny", share.HostsDeny},
			{"force user", share.ForceUser},
			{"force group", share.ForceGroup},
			{"create mask", share.CreateMask},
			{"directory mask", share.DirectoryMask},
			{"hide files", share.HideFiles},
			{"veto files", share.VetoFiles},
		} {
			if opt.value != "" {
				fmt.Fprintf(&b, "\t%s = %s\n", opt.key, opt.value)
			}
		}
		if share.MaxConnections > 0 {
			fmt.Fprintf(&b, "\tmax connections = %d\n", share.MaxConnections)
		}
		if share.InheritPermissions {
			b.WriteString("\tinherit permissions = yes\n")
		}
		if share.InheritACLs {
			b.WriteString("\tinherit acls = yes\n")
		}
		if share.InheritOwner {
			b.WriteString("\tinherit owner = yes\n")
		}
		if share.ShowDotFiles {
			b.WriteString("\thide dot files = no\n")
		}
		if share.DeleteVetoFiles {
			b.WriteString("\tdelete veto files = yes\n")
		}
		if share.WideLinks {
			b.WriteString("\twide links = yes\n")
		}
		if share.StoreDOSAttrs {
			b.WriteString("\tstore dos attributes = yes\n")
		}

		var vfs []string
		if share.ZFSACL {
			vfs = append(vfs, "zfsacl")
		}
		if share.ShadowCopy {
			vfs = append(vfs, "shadow_copy2")
		}
		if share.Recycle {
			vfs = append(vfs, "recycle")
		}
		if share.Apple || share.TimeMachine {
			vfs = append(vfs, "fruit", "streams_xattr")
		}
		if len(vfs) > 0 {
			fmt.Fprintf(&b, "\tvfs objects = %s\n", strings.Join(vfs, " "))
		}
		if share.ZFSACL {
			b.WriteString("\tnfs4:mode = special\n\tnfs4:acedup = merge\n\tnfs4:chown = yes\n")
			if share.ShadowCopy {
				b.WriteString("\tzfsacl:expose_snapdir = yes\n")
			}
		}
		if share.ShadowCopy {
			format := smbValue(share.ShadowFormat, "auto-%Y-%m-%d-%H%M")
			b.WriteString("\tshadow:snapdir = .zfs/snapshot\n")
			fmt.Fprintf(&b, "\tshadow:format = %s\n", format)
			b.WriteString("\tshadow:sort = desc\n\tshadow:localtime = yes\n")
		}
		if share.Recycle {
			repo := smbValue(share.RecycleRepository, ".recycle")
			fmt.Fprintf(&b, "\trecycle:repository = %s\n", repo)
			if share.RecycleKeepTree {
				b.WriteString("\trecycle:keeptree = yes\n")
			}
			if share.RecycleVersions {
				b.WriteString("\trecycle:versions = yes\n")
			}
			if share.RecycleTouch {
				b.WriteString("\trecycle:touch = yes\n")
			}
			if share.RecycleExclude != "" {
				fmt.Fprintf(&b, "\trecycle:exclude = %s\n", share.RecycleExclude)
			}
		}
		if share.Apple || share.TimeMachine {
			fmt.Fprintf(&b, "\tfruit:metadata = %s\n", smbValue(share.FruitMetadata, "stream"))
			fmt.Fprintf(&b, "\tfruit:resource = %s\n", smbValue(share.FruitResource, "stream"))
			b.WriteString("\tfruit:encoding = native\n")
			if share.TimeMachine {
				b.WriteString("\tfruit:time machine = yes\n")
				if share.TimeMachineMaxSize != "" {
					fmt.Fprintf(&b, "\tfruit:time machine max size = %s\n", share.TimeMachineMaxSize)
				}
			}
		}
		writeSMBExtra(&b, share.Extra)
	}
	return b.String()
}

func renderSSH(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	b.WriteString("Port 22\nPermitRootLogin prohibit-password\nPubkeyAuthentication yes\nPasswordAuthentication no\nSubsystem sftp internal-sftp\n")
	if c.Services.SSH.Enable && c.Services.SSH.SFTP {
		// Le bloc Match doit rester en fin de fichier : tout ce qui suit
		// serait conditionné au groupe SFTP.
		fmt.Fprintf(&b, "\nMatch Group %s\n\tChrootDirectory %s\n\tForceCommand internal-sftp\n\tAllowTcpForwarding no\n\tX11Forwarding no\n",
			c.Accounts.SFTPGroup, hostPath(c.Services.SSH.SFTPRoot))
	}
	return b.String()
}

// renderAccounts produit le fichier d'identités consommé au boot par le
// future script nas-accounts (phase 3). Les UID/GID viennent de config.json :
// c'est la seule source de vérité, identique pour SFTP, SMB et NFS.
func renderAccounts(c *config.Config) string {
	var b strings.Builder
	b.WriteString(generated)
	fmt.Fprintf(&b, "group %s %d\n", c.Accounts.Group, c.Accounts.GID)
	fmt.Fprintf(&b, "group %s %d\n", c.Accounts.SFTPGroup, c.Accounts.SFTPGID)
	for _, u := range c.Accounts.Users {
		fmt.Fprintf(&b, "user %s %d %d %s", u.Name, u.UID, u.GID, u.Home)
		if u.SFTP {
			b.WriteString(" sftp")
		}
		if u.SMB {
			b.WriteString(" smb")
		}
		b.WriteString("\n")
	}
	return b.String()
}
