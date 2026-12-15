package web

import (
	"os/exec"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

// reloadNFS applique immédiatement un changement d'export. mountd lit
// /etc/exports à son démarrage et nfsd doit tourner : sans redémarrage, un
// nouvel export ne serait visible qu'après un reboot. Comme pour Samba, c'est
// le prix d'un panneau d'administration qui ne ment pas.
func reloadNFS(c *config.Config) error {
	if !c.Services.NFS.Enable {
		// Arrêt best-effort : les services peuvent déjà être arrêtés.
		_ = runNFSService("mountd", "onestop")
		_ = runNFSService("nfsd", "onestop")
		return nil
	}
	for _, svc := range []string{"mountd", "nfsd"} {
		if err := runNFSService(svc, "onerestart"); err != nil {
			return err
		}
	}
	return nil
}

func runNFSService(name, action string) error {
	out, err := exec.Command("service", name, action).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text == "" {
			return i18n.Errorf("service %s %s: %w", name, action, err)
		}
		return i18n.Errorf("service %s %s: %s: %w", name, action, text, err)
	}
	return nil
}
