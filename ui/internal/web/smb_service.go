package web

import (
	"os"
	"os/exec"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

// reloadSMB applique immédiatement la configuration Samba. Sans cela, une
// modification de partage ne prendrait effet qu'au prochain reboot, ce qui n'est
// pas acceptable pour un panneau d'administration.
func reloadSMB(c *config.Config) error {
	if !c.Services.SMB.Enable {
		// Arrêt best-effort : le service peut déjà être arrêté.
		_ = runSambaService("onestop")
		return nil
	}
	return runSambaService("onerestart")
}

func runSambaService(action string) error {
	cmd := exec.Command("service", "samba_server", action)
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH=/usr/local/lib/samba4")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text == "" {
			return i18n.Errorf("service samba_server %s: %w", action, err)
		}
		return i18n.Errorf("service samba_server %s: %s: %w", action, text, err)
	}
	return nil
}
