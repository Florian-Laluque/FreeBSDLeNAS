package nasctl

import (
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/vmbhyve"
)

// VMsSync (re)génère la configuration vm-bhyve sur le dataset. Appelé après
// l'import des pools, quand le dataset est réellement monté.
func VMsSync(cfgPath string) error {
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	m, err := vmbhyve.New(c)
	if err != nil {
		return err
	}
	return m.Sync()
}
