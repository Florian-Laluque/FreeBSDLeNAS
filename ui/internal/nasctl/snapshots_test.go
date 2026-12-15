package nasctl

import (
	"testing"
	"time"
)

func TestParseSnapshotsPrefix(t *testing.T) {
	out := "tank/data@auto-20260101-0000\t1700000000\n" +
		"tank/data@manual\t1700000100\n" +
		"tank/data@auto-20260102-0000\t1700086400\n"
	snaps := parseSnapshots(out, "auto")
	if len(snaps) != 2 {
		t.Fatalf("attendu 2 snapshots, obtenu %d: %+v", len(snaps), snaps)
	}
	if snaps[0].Name != "tank/data@auto-20260101-0000" || snaps[1].Creation != 1700086400 {
		t.Fatalf("parsing inattendu: %+v", snaps)
	}
}

func TestSnapshotPlan(t *testing.T) {
	now := time.Unix(1700100000, 0)
	old := []snapshotInfo{
		{Name: "d@auto-1", Creation: now.Unix() - 3*3600},
		{Name: "d@auto-2", Creation: now.Unix() - 2*3600},
	}
	// Intervalle 24 h, dernier il y a 2 h : pas de création.
	create, destroy := snapshotPlan(old, 24, 5, now, false)
	if create || len(destroy) != 0 {
		t.Fatalf("création inattendue: create=%v destroy=%v", create, destroy)
	}
	// --now crée et la rétention à 2 supprime le plus ancien.
	create, destroy = snapshotPlan(old, 24, 2, now, true)
	if !create || len(destroy) != 1 || destroy[0] != "d@auto-1" {
		t.Fatalf("plan inattendu: create=%v destroy=%v", create, destroy)
	}
	// Aucun snapshot : création.
	create, destroy = snapshotPlan(nil, 24, 2, now, false)
	if !create || len(destroy) != 0 {
		t.Fatalf("création initiale attendue: create=%v destroy=%v", create, destroy)
	}
}
