package nasctl

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/tlsutil"
)

// CfgWrite lit la nouvelle configuration sur stdin puis applique le protocole.
func CfgWrite(args []string, cfgPath string) error {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return fmt.Errorf("lecture stdin: %w", err)
	}
	return Write(cfgPath, data)
}

// Write applique le protocole cfg-write :
//
//	mount rw -> cp .prev -> write tmp + rename -> sync -> mount ro -> apply-config
//
// En cas d'erreur, /conf est remonté en lecture seule avant de renvoyer.
func Write(cfgPath string, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("configuration vide")
	}
	if !json.Valid(data) {
		return fmt.Errorf("JSON invalide en entrée")
	}

	_, mnt := confPaths()
	expected := filepath.Join(mnt, "config.json")
	if filepath.Clean(cfgPath) != expected {
		return fmt.Errorf("cfg-write refuse d'écrire hors de %s", expected)
	}

	dir := filepath.Dir(cfgPath)
	prev := cfgPath + ".prev"
	tmp := filepath.Join(dir, ".config.json.tmp")

	steps := []struct {
		name string
		fn   func() error
	}{
		{"mount rw", func() error { return mountConf(true) }},
		{"tls self-signé", func() error {
			dir := os.Getenv("NAS_TLS_DIR")
			if dir == "" {
				dir = filepath.Join(mnt, "ui")
			}
			_, _, err := tlsutil.Ensure(dir)
			return err
		}},
		{"backup .prev", func() error { return copyFile(cfgPath, prev) }},
		{"write tmp", func() error { return os.WriteFile(tmp, data, 0o640) }},
		{"rename", func() error { return os.Rename(tmp, cfgPath) }},
		{"sync", func() error { return run("sync") }},
		{"mount ro", func() error { return mountConf(false) }},
		{"apply-config", func() error { return run("/usr/local/sbin/apply-config") }},
	}

	for i, s := range steps {
		if err := s.fn(); err != nil {
			// Ne jamais laisser /conf en RW, même après un échec.
			_ = mountConf(false)
			return fmt.Errorf("cfg-write: étape %d (%s): %w", i+1, s.name, err)
		}
	}
	return nil
}

// confPaths renvoie le périphérique et le point de montage de la partition
// de configuration. Les variables d'environnement servent aux tests.
func confPaths() (dev, mnt string) {
	dev = os.Getenv("NAS_CONF_DEV")
	if dev == "" {
		dev = "/dev/gpt/nascfg"
	}
	mnt = os.Getenv("NAS_CONF_MNT")
	if mnt == "" {
		mnt = "/conf"
	}
	return dev, mnt
}

// mountConf bascule /conf en lecture/écriture ou en lecture seule. Le premier
// mount échoue si le système de fichiers est déjà monté ; mount -u le met à jour.
func mountConf(rw bool) error {
	dev, mnt := confPaths()
	mode := "ro"
	if rw {
		mode = "rw"
	}
	if err := run("mount", "-o", mode, dev, mnt); err != nil {
		return run("mount", "-u", "-o", mode, dev, mnt)
	}
	return nil
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if os.IsNotExist(err) {
		// Premier écriture : pas encore de .prev.
		return nil
	}
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o640)
}
