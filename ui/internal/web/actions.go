package web

import (
	"regexp"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

var (
	poolNameRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	datasetNameRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*(/[A-Za-z0-9][A-Za-z0-9_.-]*)+$`)
	snapshotNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]*$`)
)

func poolIndex(c *config.Config, name string) int {
	for i := range c.Storage.Pools {
		if c.Storage.Pools[i].Name == name {
			return i
		}
	}
	return -1
}

// addPool ajoute un pool (le champ historique pool est aligné si besoin).
func addPool(c *config.Config, name string) error {
	name = strings.TrimSpace(name)
	if !poolNameRE.MatchString(name) {
		return i18n.Errorf("nom de pool invalide: %q", name)
	}
	if poolIndex(c, name) >= 0 {
		return i18n.Errorf("pool déjà déclaré: %s", name)
	}
	c.Storage.Pools = append(c.Storage.Pools, config.Pool{Name: name})
	if c.Storage.Pool == "" {
		c.Storage.Pool = name
	}
	return nil
}

func removePool(c *config.Config, name string) {
	pools := make([]config.Pool, 0, len(c.Storage.Pools))
	for _, p := range c.Storage.Pools {
		if p.Name != name {
			pools = append(pools, p)
		}
	}
	c.Storage.Pools = pools
	if c.Storage.Pool == name {
		c.Storage.Pool = ""
		if len(c.Storage.Pools) > 0 {
			c.Storage.Pool = c.Storage.Pools[0].Name
		}
	}
}

func addDataset(c *config.Config, pool, name, mountpoint string) error {
	i := poolIndex(c, pool)
	if i < 0 {
		return i18n.Errorf("pool inconnu: %s", pool)
	}
	name = strings.TrimSpace(name)
	if !strings.HasPrefix(name, pool+"/") || !datasetNameRE.MatchString(name) {
		return i18n.Errorf("dataset invalide: %q (attendu %s/...)", name, pool)
	}
	for _, d := range c.Storage.Pools[i].Datasets {
		if d.Name == name {
			return i18n.Errorf("dataset déjà déclaré: %s", name)
		}
	}
	c.Storage.Pools[i].Datasets = append(c.Storage.Pools[i].Datasets, config.Dataset{
		Name: name, Mountpoint: strings.TrimSpace(mountpoint),
	})
	return nil
}

func removeDataset(c *config.Config, pool, name string) {
	i := poolIndex(c, pool)
	if i < 0 {
		return
	}
	ds := make([]config.Dataset, 0, len(c.Storage.Pools[i].Datasets))
	for _, d := range c.Storage.Pools[i].Datasets {
		if d.Name != name {
			ds = append(ds, d)
		}
	}
	c.Storage.Pools[i].Datasets = ds
}

func addSMBShare(c *config.Config, name, path string, readonly bool) error {
	share := config.SMShare{Name: name, Path: path, Readonly: readonly}
	return addSMBShareFull(c, share)
}

// addSMBShareFull ajoute un partage complet, active SMB et vérifie l'unicité
// des noms sans tenir compte de la casse (Samba est insensible à la casse).
func addSMBShareFull(c *config.Config, share config.SMShare) error {
	share.Name = strings.TrimSpace(share.Name)
	share.Path = strings.TrimSpace(share.Path)
	if share.Name == "" || share.Path == "" {
		return i18n.Errorf("nom et chemin requis")
	}
	for _, s := range c.Services.SMB.Shares {
		if strings.EqualFold(s.Name, share.Name) {
			return i18n.Errorf("partage déjà déclaré: %s", share.Name)
		}
	}
	c.Services.SMB.Shares = append(c.Services.SMB.Shares, share)
	c.Services.SMB.Enable = true
	return nil
}

func updateSMBShare(c *config.Config, original string, share config.SMShare) error {
	share.Name = strings.TrimSpace(share.Name)
	share.Path = strings.TrimSpace(share.Path)
	if share.Name == "" || share.Path == "" {
		return i18n.Errorf("nom et chemin requis")
	}
	idx := -1
	for i, s := range c.Services.SMB.Shares {
		if strings.EqualFold(s.Name, original) {
			idx = i
			continue
		}
		if strings.EqualFold(s.Name, share.Name) {
			return i18n.Errorf("partage déjà déclaré: %s", share.Name)
		}
	}
	if idx < 0 {
		return i18n.Errorf("partage inconnu: %s", original)
	}
	c.Services.SMB.Shares[idx] = share
	return nil
}

func removeSMBShare(c *config.Config, name string) {
	shares := make([]config.SMShare, 0, len(c.Services.SMB.Shares))
	for _, s := range c.Services.SMB.Shares {
		if !strings.EqualFold(s.Name, name) {
			shares = append(shares, s)
		}
	}
	c.Services.SMB.Shares = shares
	if len(shares) == 0 {
		c.Services.SMB.Enable = false
	}
}

func addNFSExport(c *config.Config, path, clients, options string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return i18n.Errorf("chemin requis")
	}
	for _, e := range c.Services.NFS.Exports {
		if e.Path == path {
			return i18n.Errorf("export déjà déclaré: %s", path)
		}
	}
	if options == "" {
		options = "rw"
	}
	if clients == "" {
		clients = "*"
	}
	c.Services.NFS.Exports = append(c.Services.NFS.Exports, config.NFSExport{
		Path: path, Clients: clients, Options: options,
	})
	c.Services.NFS.Enable = true
	return nil
}

func removeNFSExport(c *config.Config, path string) {
	exports := make([]config.NFSExport, 0, len(c.Services.NFS.Exports))
	for _, e := range c.Services.NFS.Exports {
		if e.Path != path {
			exports = append(exports, e)
		}
	}
	c.Services.NFS.Exports = exports
	if len(exports) == 0 {
		c.Services.NFS.Enable = false
	}
}
