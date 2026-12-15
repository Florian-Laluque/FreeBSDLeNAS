package web

import (
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func TestStorageActions(t *testing.T) {
	c := config.Default()
	if err := addPool(c, "zdata"); err != nil {
		t.Fatal(err)
	}
	if err := addDataset(c, "zdata", "zdata/public", "/mnt/zdata/public"); err != nil {
		t.Fatal(err)
	}
	if len(c.Storage.Pools) != 1 || len(c.Storage.Pools[0].Datasets) != 1 {
		t.Fatalf("pools: %+v", c.Storage.Pools)
	}
	if err := addDataset(c, "zdata", "autre", ""); err == nil {
		t.Fatal("un dataset hors du pool doit être refusé")
	}
	removeDataset(c, "zdata", "zdata/public")
	if len(c.Storage.Pools[0].Datasets) != 0 {
		t.Fatal("dataset non supprimé")
	}
	removePool(c, "zdata")
	if len(c.Storage.Pools) != 0 {
		t.Fatal("pool non supprimé")
	}
}

func TestShareActions(t *testing.T) {
	c := config.Default()
	if err := addSMBShare(c, "public", "/mnt/zdata/public", false); err != nil {
		t.Fatal(err)
	}
	if !c.Services.SMB.Enable {
		t.Fatal("SMB doit être activé")
	}
	if err := addNFSExport(c, "/mnt/zdata/public", "192.168.1.0/24", "rw"); err != nil {
		t.Fatal(err)
	}
	if !c.Services.NFS.Enable {
		t.Fatal("NFS doit être activé")
	}
	removeSMBShare(c, "public")
	removeNFSExport(c, "/mnt/zdata/public")
	if c.Services.SMB.Enable || c.Services.NFS.Enable {
		t.Fatal("les services doivent être désactivés quand il n'y a plus de partages")
	}
}
