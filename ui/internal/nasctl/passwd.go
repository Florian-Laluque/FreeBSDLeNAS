package nasctl

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/auth"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

// Passwd réinitialise le mot de passe admin depuis la console. C'est la
// procédure de secours si le mot de passe de l'UI est perdu : elle passe par le
// protocole cfg-write, comme l'UI, et ne stocke jamais le mot de passe en clair.
func Passwd(args []string, cfgPath string) error {
	c, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Nouveau mot de passe administrateur (8 caractères minimum) :")
	first, err := readPassword()
	if err != nil {
		return fmt.Errorf("lecture du mot de passe: %w", err)
	}
	if len(first) < 8 {
		return fmt.Errorf("mot de passe trop court (8 caractères minimum)")
	}
	fmt.Fprintln(os.Stderr, "Confirmez le mot de passe :")
	second, err := readPassword()
	if err != nil {
		return fmt.Errorf("lecture de la confirmation: %w", err)
	}
	if first != second {
		return fmt.Errorf("les mots de passe ne correspondent pas")
	}
	hash, err := auth.Hash(first)
	if err != nil {
		return err
	}
	c.System.AdminPasswordHash = hash
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := Write(cfgPath, data); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Mot de passe administrateur mis à jour. Redémarrez l'UI pour invalider les anciennes sessions.")
	return nil
}

func readPassword() (string, error) {
	restore := disableEcho()
	defer restore()
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Fprintln(os.Stderr)
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// disableEcho coupe l'écho du terminal si stdin est un TTY. En mode pipe
// (automatisation), il ne fait rien.
func disableEcho() func() {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return func() {}
	}
	if err := exec.Command("stty", "-echo").Run(); err != nil {
		return func() {}
	}
	return func() { _ = exec.Command("stty", "echo").Run() }
}
