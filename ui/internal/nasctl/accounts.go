package nasctl

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func AccountsApply(cfgPath string) error {
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	if err := config.Validate(c); err != nil {
		return fmt.Errorf("configuration invalide: %w", err)
	}
	return applyAccounts(c)
}

func pwRun(args ...string) (string, error) {
	out, err := exec.Command("/usr/sbin/pw", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func pwRunStdin(stdin string, args ...string) (string, error) {
	cmd := exec.Command("/usr/sbin/pw", args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// pwField extrait un champ numérique de la sortie « name:*:id:... » de pw.
func pwField(out string, idx int) (int, error) {
	parts := strings.Split(strings.TrimSpace(out), ":")
	if len(parts) <= idx {
		return 0, fmt.Errorf("sortie pw inattendue: %q", out)
	}
	return strconv.Atoi(parts[idx])
}

func ensureGroup(name string, gid int) error {
	if name == "" || gid <= 0 {
		return nil
	}
	out, err := pwRun("groupshow", name)
	if err != nil {
		if out, err := pwRun("groupadd", "-n", name, "-g", strconv.Itoa(gid)); err != nil {
			return fmt.Errorf("pw groupadd %s: %s: %w", name, out, err)
		}
		return nil
	}
	// Un GID existant différent n'est jamais modifié : cela réaffecterait
	// silencieusement les fichiers de l'ancien groupe.
	cur, err := pwField(out, 2)
	if err != nil {
		return fmt.Errorf("groupe %s: %w", name, err)
	}
	if cur != gid {
		return fmt.Errorf("le groupe %s existe déjà avec GID %d (config %d) ; changement refusé", name, cur, gid)
	}
	return nil
}

func accountHome(home string) (string, error) {
	home = strings.TrimSpace(home)
	if home == "" {
		return "", fmt.Errorf("home vide")
	}
	if !strings.HasPrefix(home, "/") {
		home = "/mnt/" + home
	}
	if !strings.HasPrefix(home, "/mnt/") || strings.Contains(home, "..") {
		return "", fmt.Errorf("home invalide: %q (attendu sous /mnt)", home)
	}
	return home, nil
}

func ensureUser(u config.AccountUser, sftpGroup string) error {
	home, err := accountHome(u.Home)
	if err != nil {
		return fmt.Errorf("compte %s: %w", u.Name, err)
	}
	shell := "/usr/sbin/nologin"
	if u.SFTP {
		shell = "/bin/sh"
	}
	out, err := pwRun("usershow", u.Name)
	if err != nil {
		out, err := pwRun("useradd", "-n", u.Name, "-u", strconv.Itoa(u.UID),
			"-g", strconv.Itoa(u.GID), "-d", home, "-s", shell,
			"-c", "FreeBSDLeNAS user")
		if err != nil {
			return fmt.Errorf("pw useradd %s: %s: %w", u.Name, out, err)
		}
	} else {
		// Même règle que pour les groupes : un UID existant différent n'est
		// jamais réécrit, car les fichiers ne suivraient pas.
		cur, err := pwField(out, 2)
		if err != nil {
			return fmt.Errorf("compte %s: %w", u.Name, err)
		}
		if cur != u.UID {
			return fmt.Errorf("le compte %s existe déjà avec UID %d (config %d) ; changement refusé", u.Name, cur, u.UID)
		}
		if out, err := pwRun("usermod", u.Name, "-g", strconv.Itoa(u.GID),
			"-d", home, "-s", shell); err != nil {
			return fmt.Errorf("pw usermod %s: %s: %w", u.Name, out, err)
		}
	}
	if u.PasswordHash != "" {
		out, err := pwRunStdin(u.PasswordHash+"\n", "usermod", "-n", u.Name, "-H", "0")
		if err != nil {
			return fmt.Errorf("pw usermod -H %s: %s: %w", u.Name, out, err)
		}
	}
	if err := os.MkdirAll(home, 0o750); err != nil {
		return fmt.Errorf("home %s: %w", home, err)
	}
	if err := os.Chmod(home, 0o750); err != nil {
		return fmt.Errorf("chmod %s: %w", home, err)
	}
	if err := os.Chown(home, u.UID, u.GID); err != nil {
		return fmt.Errorf("chown %s: %w", home, err)
	}
	if u.SFTP && sftpGroup != "" {
		_, _ = pwRun("groupmod", sftpGroup, "-m", u.Name)
	} else if sftpGroup != "" {
		_, _ = pwRun("groupmod", sftpGroup, "-d", u.Name)
	}
	return nil
}

// ensureSFTPRoot prépare la racine du chroot SFTP : sshd exige un répertoire
// appartenant à root et non inscriptible par l'utilisateur.
func ensureSFTPRoot(c *config.Config) error {
	if !c.Services.SSH.Enable || !c.Services.SSH.SFTP {
		return nil
	}
	root, err := accountHome(c.Services.SSH.SFTPRoot)
	if err != nil {
		return fmt.Errorf("services.ssh.sftp_root: %w", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("sftp_root %s: %w", root, err)
	}
	if err := os.Chmod(root, 0o755); err != nil {
		return fmt.Errorf("chmod sftp_root %s: %w", root, err)
	}
	if err := os.Chown(root, 0, 0); err != nil {
		return fmt.Errorf("chown sftp_root %s: %w", root, err)
	}
	return nil
}

func applyAccounts(c *config.Config) error {
	if err := ensureSFTPRoot(c); err != nil {
		return err
	}
	// Au boot, /var/db/samba4 est vide : restaurer l'état Samba persisté sur
	// /conf avant le démarrage de samba_server. Si les fichiers RAM existent
	// déjà (appel depuis l'UI), ne pas écraser un changement récent.
	if err := restoreSambaStateIfMissing(); err != nil {
		return fmt.Errorf("restauration de l'état Samba: %w", err)
	}
	a := c.Accounts
	if a.Group == "" && len(a.Users) == 0 {
		return nil
	}
	if a.Group != "" {
		if err := ensureGroup(a.Group, a.GID); err != nil {
			return err
		}
	}
	if a.SFTPGroup != "" {
		if err := ensureGroup(a.SFTPGroup, a.SFTPGID); err != nil {
			return err
		}
	}
	for _, u := range a.Users {
		if err := ensureUser(u, a.SFTPGroup); err != nil {
			return err
		}
	}
	return nil
}
