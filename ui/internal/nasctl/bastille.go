package nasctl

import (
	"fmt"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/bastille"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func BastilleSync(cfgPath string) error {
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	m, err := bastille.New(c)
	if err != nil {
		return err
	}
	return m.Sync()
}

func BastilleStart(cfgPath string) error {
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	if !c.Jails.Enable {
		return nil
	}
	m, err := bastille.New(c)
	if err != nil {
		return err
	}
	if err := m.Sync(); err != nil {
		return err
	}
	if err := m.EnsureLoopback(); err != nil {
		return err
	}
	for _, e := range c.Jails.Entries {
		if err := m.AddAlias(e); err != nil {
			return err
		}
	}
	jails, err := m.ListJails()
	if err != nil {
		return err
	}
	// Démarrage idempotent : uniquement les jails arrêtées avec boot=on.
	for _, j := range jails {
		if !strings.EqualFold(j.State, "down") || !strings.EqualFold(j.Boot, "on") {
			continue
		}
		if out, err := m.Start(j.Name); err != nil {
			return fmt.Errorf("%s: %w", out, err)
		}
	}
	return nil
}

func BastilleStop(cfgPath string) error {
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	m, err := bastille.New(c)
	if err != nil {
		return nil // pas configuré : rien à arrêter
	}
	_, _ = m.StopAll()
	for _, e := range c.Jails.Entries {
		m.RemoveAlias(e)
	}
	return nil
}
