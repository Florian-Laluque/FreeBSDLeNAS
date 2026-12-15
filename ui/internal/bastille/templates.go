package bastille

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const CatalogURL = "https://github.com/BastilleBSD/templates"

//go:embed embedded
var builtinFS embed.FS

type TemplateInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// BuiltinTemplates sont livrés avec le binaire et matérialisés dans
// <prefix>/templates avant application. Ils ne dépendent pas de GitHub.
var BuiltinTemplates = []TemplateInfo{
	{Name: "www/garage", Description: "Stockage objet S3 Garage (single-node, local)"},
}

func BuiltinCatalog() []TemplateInfo {
	return append([]TemplateInfo(nil), BuiltinTemplates...)
}

func IsBuiltinTemplate(name string) bool {
	for _, t := range BuiltinTemplates {
		if t.Name == name {
			return true
		}
	}
	return false
}

// EnsureBuiltinTemplate écrit les fichiers du template embarqué sous
// <prefix>/templates/<name>. Les fichiers existants sont remplacés : le
// template est géré par l'appliance, pas par l'administrateur.
func (m *Manager) EnsureBuiltinTemplate(name string) error {
	if !IsBuiltinTemplate(name) {
		return fmt.Errorf("template embarqué inconnu: %s", name)
	}
	root := filepath.Join("embedded", filepath.FromSlash(name))
	sub, err := fs.Sub(builtinFS, root)
	if err != nil {
		return fmt.Errorf("template embarqué %s: %w", name, err)
	}
	dstRoot := filepath.Join(m.Prefix, "templates", filepath.FromSlash(name))
	err = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		dst := filepath.Join(dstRoot, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := fs.ReadFile(sub, path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		return fmt.Errorf("matérialisation du template %s: %w", name, err)
	}
	return nil
}

// DefaultCatalog est le catalogue du dépôt BastilleBSD/templates. Il est
// embarqué pour rester disponible sans accès GitHub ; l'UI peut le rafraîchir.
var DefaultCatalog = []TemplateInfo{
	{Name: "databases/influxdb", Description: "Base de données time-series InfluxDB"},
	{Name: "databases/mariadb-server", Description: "Serveur MariaDB"},
	{Name: "databases/memcached", Description: "Cache mémoire Memcached"},
	{Name: "databases/mysql-server", Description: "Serveur MySQL"},
	{Name: "databases/percona", Description: "Serveur Percona"},
	{Name: "databases/postgresql17-server", Description: "Serveur PostgreSQL 17"},
	{Name: "databases/redis", Description: "Cache/clé-valeur Redis"},
	{Name: "databases/tile38-server", Description: "Base géospatiale Tile38"},
	{Name: "devel/jenkins", Description: "Serveur d'intégration Jenkins"},
	{Name: "dns/dnsmasq", Description: "DNS/DHCP Dnsmasq"},
	{Name: "dns/unbound", Description: "Résolveur DNS Unbound"},
	{Name: "dns/unbound-adblock", Description: "Unbound avec blocage publicitaire"},
	{Name: "games/minecraft-server", Description: "Serveur Minecraft"},
	{Name: "java/openjdk", Description: "Environnement Java OpenJDK"},
	{Name: "lang/go", Description: "Environnement Go"},
	{Name: "lang/go-devel", Description: "Environnement Go (développement)"},
	{Name: "lang/go119", Description: "Environnement Go 1.19"},
	{Name: "lang/go120", Description: "Environnement Go 1.20"},
	{Name: "lang/go121", Description: "Environnement Go 1.21"},
	{Name: "lang/luajit", Description: "LuaJIT"},
	{Name: "lang/perl", Description: "Environnement Perl"},
	{Name: "lang/php", Description: "Environnement PHP"},
	{Name: "lang/python", Description: "Environnement Python"},
	{Name: "lang/ruby", Description: "Environnement Ruby"},
	{Name: "lang/rust", Description: "Environnement Rust"},
	{Name: "mail/postfix", Description: "Serveur SMTP Postfix"},
	{Name: "misc/n8n", Description: "Automatisation n8n"},
	{Name: "misc/uptime-kuma", Description: "Supervision Uptime Kuma"},
	{Name: "multimedia/jellyfin", Description: "Serveur multimédia Jellyfin"},
	{Name: "multimedia/plexmediaserver", Description: "Serveur multimédia Plex"},
	{Name: "multimedia/plexmediaserver-plexpass", Description: "Plex avec Plex Pass"},
	{Name: "net-mgmt/prometheus", Description: "Supervision Prometheus"},
	{Name: "net-mgmt/semaphore", Description: "Interface Ansible Semaphore"},
	{Name: "net-mgmt/telegraf", Description: "Collecteur de métriques Telegraf"},
	{Name: "net-mgmt/unifi", Description: "Contrôleur UniFi"},
	{Name: "net-mgmt/zabbix-agent", Description: "Agent Zabbix"},
	{Name: "net-mgmt/zabbix-server", Description: "Serveur Zabbix"},
	{Name: "net-p2p/bazarr", Description: "Sous-titres Bazarr"},
	{Name: "net-p2p/lidarr", Description: "Musique Lidarr"},
	{Name: "net-p2p/prowlarr", Description: "Indexeurs Prowlarr"},
	{Name: "net-p2p/radarr", Description: "Films Radarr"},
	{Name: "net-p2p/sonarr", Description: "Séries Sonarr"},
	{Name: "net/asterisk", Description: "Téléphonie Asterisk"},
	{Name: "net/kafka", Description: "Bus d'événements Kafka"},
	{Name: "net/keycloak", Description: "IAM Keycloak"},
	{Name: "security/openssh-server", Description: "Serveur OpenSSH"},
	{Name: "security/vault", Description: "Gestion de secrets Vault"},
	{Name: "shells/zsh-antigen", Description: "Shell Zsh + Antigen"},
	{Name: "sysutils/bastille", Description: "Bastille dans une jail"},
	{Name: "sysutils/consul", Description: "Service discovery Consul"},
	{Name: "sysutils/rocinante", Description: "Rocinante"},
	{Name: "sysutils/salt-master", Description: "Salt Master"},
	{Name: "sysutils/salt-minion", Description: "Salt Minion"},
	{Name: "sysutils/syslog-ng", Description: "Centralisation de logs syslog-ng"},
	{Name: "sysutils/tarsnap", Description: "Sauvegarde Tarsnap"},
	{Name: "textproc/elasticsearch", Description: "Moteur de recherche Elasticsearch"},
	{Name: "textproc/kibana", Description: "Visualisation Kibana"},
	{Name: "www/adguardhome", Description: "DNS filtrant AdGuard Home"},
	{Name: "www/adguardhome-exporter", Description: "Exporteur Prometheus AdGuard"},
	{Name: "www/apache", Description: "Serveur web Apache"},
	{Name: "www/caddy", Description: "Serveur web/reverse proxy Caddy"},
	{Name: "www/firefox", Description: "Firefox dans une jail"},
	{Name: "www/forgejo", Description: "Forge Git Forgejo"},
	{Name: "www/gitea", Description: "Forge Git Gitea"},
	{Name: "www/gitlab-ce", Description: "Forge GitLab CE"},
	{Name: "www/go-anubis", Description: "Anti-bot Anubis"},
	{Name: "www/grafana", Description: "Visualisation Grafana"},
	{Name: "www/guacamole", Description: "Passerelle RDP/SSH Guacamole"},
	{Name: "www/haproxy", Description: "Répartiteur HAProxy"},
	{Name: "www/garage", Description: "Stockage objet S3 Garage (single-node, local)"},
	{Name: "www/minio", Description: "Stockage objet MinIO"},
	{Name: "www/nextcloud", Description: "Cloud Nextcloud (Apache + MariaDB)"},
	{Name: "www/nginx", Description: "Serveur web Nginx"},
	{Name: "www/nginx-poudriere", Description: "Nginx pour Poudriere"},
	{Name: "www/nginx-poudriere-pkg-conf", Description: "Nginx Poudriere + dépôt pkg"},
	{Name: "www/node", Description: "Runtime Node.js"},
	{Name: "www/npm", Description: "Gestionnaire npm"},
	{Name: "www/traefik", Description: "Reverse proxy Traefik"},
	{Name: "www/varnish", Description: "Cache HTTP Varnish"},
	{Name: "www/wordpress", Description: "CMS WordPress"},
	{Name: "www/yarn", Description: "Gestionnaire Yarn"},
}

func DescribeTemplate(name string) string {
	for _, t := range DefaultCatalog {
		if t.Name == name {
			return t.Description
		}
	}
	return ""
}

// InstalledTemplates liste les templates présents sous templatesdir.
func (m *Manager) InstalledTemplates() []string {
	root := filepath.Join(m.Prefix, "templates")
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "Bastillefile" {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err == nil && rel != "." {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func (m *Manager) TemplateAvailable(name string) bool {
	if !isTemplatePath(name) {
		return false
	}
	_, err := os.Stat(filepath.Join(m.Prefix, "templates", filepath.FromSlash(name), "Bastillefile"))
	return err == nil
}

func isTemplatePath(name string) bool {
	parts := strings.Split(name, "/")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, " \t\r\n\\;") {
			return false
		}
	}
	return true
}

func (m *Manager) BootstrapTemplate(url string, out io.Writer) error {
	if err := m.Sync(); err != nil {
		return err
	}
	return m.stream(out, "bootstrap", url)
}

// ApplyTemplateTo applique un template à une jail, avec auto-start si besoin.
func (m *Manager) ApplyTemplateTo(target, template string, args []string, out io.Writer) error {
	if target == "" || template == "" {
		return fmt.Errorf("cible et template requis")
	}
	if err := m.Sync(); err != nil {
		return err
	}
	cmdArgs := []string{"template", "-a", target, template}
	for _, arg := range args {
		cmdArgs = append(cmdArgs, "--arg", arg)
	}
	return m.stream(out, cmdArgs...)
}
