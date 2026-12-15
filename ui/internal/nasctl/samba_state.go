package nasctl

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

const (
	sambaPrivateDir = "/var/db/samba4/private"
	sambaConfPath   = "/usr/local/etc/smb4.conf"
)

// Seuls les fichiers nécessaires à l'authentification locale sont persistés.
// Les sockets et caches restent en RAM.
var sambaStateFiles = []string{"passdb.tdb", "secrets.tdb"}

// persistSambaState copie l'état Samba de la RAM vers /conf, en remontant
// brièvement la partition de configuration en lecture/écriture.
func persistSambaState() error {
	if err := mountConf(true); err != nil {
		return fmt.Errorf("montage /conf RW: %w", err)
	}
	defer func() { _ = mountConf(false) }()

	_, mnt := confPaths()
	dir := filepath.Join(mnt, "samba")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("création %s: %w", dir, err)
	}
	for _, name := range sambaStateFiles {
		src := filepath.Join(sambaPrivateDir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(dir, name)
		if err := copyFile(src, dst); err != nil {
			return fmt.Errorf("copie %s: %w", name, err)
		}
		if err := os.Chmod(dst, 0o600); err != nil {
			return fmt.Errorf("chmod %s: %w", dst, err)
		}
	}
	return run("sync")
}

// restoreSambaStateIfMissing restaure les fichiers absents de la RAM. Au boot,
// /var/db/samba4 est vide ; après un changement de mot de passe en cours de
// session, les fichiers RAM existent et ne sont pas écrasés.
func restoreSambaStateIfMissing() error {
	_, mnt := confPaths()
	srcDir := filepath.Join(mnt, "samba")
	if err := os.MkdirAll(sambaPrivateDir, 0o700); err != nil {
		return fmt.Errorf("création %s: %w", sambaPrivateDir, err)
	}
	for _, name := range sambaStateFiles {
		dst := filepath.Join(sambaPrivateDir, name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		src := filepath.Join(srcDir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := copyFile(src, dst); err != nil {
			return fmt.Errorf("copie %s: %w", name, err)
		}
		if err := os.Chmod(dst, 0o600); err != nil {
			return fmt.Errorf("chmod %s: %w", dst, err)
		}
	}
	return nil
}

func setSMBPassword(name, password string) error {
	if err := os.MkdirAll(sambaPrivateDir, 0o700); err != nil {
		return fmt.Errorf("création %s: %w", sambaPrivateDir, err)
	}
	bin, err := exec.LookPath("smbpasswd")
	if err != nil {
		bin = "/usr/local/bin/smbpasswd"
	}
	cmd := exec.Command(bin, "-s", "-a", "-c", sambaConfPath, name)
	cmd.Stdin = strings.NewReader(password + "\n" + password + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("smbpasswd %s: %s: %w", name, strings.TrimSpace(string(out)), err)
	}
	// Force la création de secrets.tdb (SID local) avant la persistance : sans
	// lui, le SID changerait au prochain boot et le passdb deviendrait incohérent.
	if netBin, err := exec.LookPath("net"); err == nil {
		_, _ = exec.Command(netBin, "getlocalsid").CombinedOutput()
	}
	return nil
}

// DeleteSMBUser retire l'entrée tdbsam d'un compte. Le compte système et son
// home restent gérés séparément (ils ne sont pas détruits).
func DeleteSMBUser(name string) error {
	bin, err := exec.LookPath("smbpasswd")
	if err != nil {
		bin = "/usr/local/bin/smbpasswd"
	}
	cmd := exec.Command(bin, "-x", "-c", sambaConfPath, name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.ToLower(string(out))
		if strings.Contains(msg, "not found") || strings.Contains(msg, "no such") ||
			strings.Contains(msg, "does not exist") || strings.Contains(msg, "failed to find") {
			return nil
		}
		return fmt.Errorf("smbpasswd -x %s: %s: %w", name, strings.TrimSpace(string(out)), err)
	}
	return persistSambaState()
}

// readPasswordHash relit le hash crypt(3) écrit par pw dans /etc/master.passwd.
func readPasswordHash(name string) (string, error) {
	b, err := os.ReadFile("/etc/master.passwd")
	if err != nil {
		return "", fmt.Errorf("lecture /etc/master.passwd: %w", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		parts := strings.Split(line, ":")
		if len(parts) < 2 || parts[0] != name {
			continue
		}
		hash := parts[1]
		if hash == "" || hash == "*" || strings.HasPrefix(hash, "!") {
			return "", fmt.Errorf("mot de passe système non défini pour %s", name)
		}
		return hash, nil
	}
	return "", fmt.Errorf("compte %s absent de /etc/master.passwd", name)
}

// SetAccountPassword applique le même mot de passe au compte système et, si le
// compte est déclaré SMB, au backend tdbsam local. Il renvoie le hash système
// à stocker dans config.json pour le réappliquer au boot.
func SetAccountPassword(cfgPath, name, password string) (string, error) {
	if len(password) < 8 {
		return "", fmt.Errorf("mot de passe trop court (8 caractères minimum)")
	}
	if strings.ContainsAny(password, "\r\n") {
		return "", fmt.Errorf("saut de ligne interdit dans le mot de passe")
	}
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return "", err
	}
	if err := config.Validate(c); err != nil {
		return "", fmt.Errorf("configuration invalide: %w", err)
	}
	var user *config.AccountUser
	for i := range c.Accounts.Users {
		if c.Accounts.Users[i].Name == name {
			user = &c.Accounts.Users[i]
			break
		}
	}
	if user == nil {
		return "", fmt.Errorf("compte inconnu: %s", name)
	}

	cmd := exec.Command("/usr/sbin/pw", "usermod", "-n", name, "-h", "0")
	cmd.Stdin = strings.NewReader(password + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("pw usermod %s: %s: %w", name, strings.TrimSpace(string(out)), err)
	}
	hash, err := readPasswordHash(name)
	if err != nil {
		return "", err
	}
	if user.SMB {
		if err := setSMBPassword(name, password); err != nil {
			return "", err
		}
		if err := persistSambaState(); err != nil {
			return "", fmt.Errorf("état Samba non persisté: %w", err)
		}
	}
	return hash, nil
}
