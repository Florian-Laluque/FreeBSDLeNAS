package zfs

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func testProbe(gpart, labels, signature string, zero bool) classifyProbe {
	return classifyProbe{
		partitions: func(string) (string, error) { return gpart, nil },
		labels:     func(string) (string, error) { return labels, nil },
		signature:  func(string) (string, error) { return signature, nil },
		zero:       func(string, int64) bool { return zero },
	}
}

var errNotFound = errors.New("not found")

func TestClassifyEmptyGPT(t *testing.T) {
	gpart := "=>      40  4194264  da1  GPT  (4.0G)\n\t40  4194264    -  free  -  (4.0G)"
	c := classifyWith(Disk{Name: "da1", MediasizeBytes: 4294967296, Sectorsize: 512},
		"", nil, "", nil, testProbe(gpart, "", "", false))
	if c.State != StateEmpty || !c.HasGPT {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
}

func TestClassifyEmptyZFSPartition(t *testing.T) {
	gpart := "=>      40  4194264  da1  GPT  (4.0G)\n\t40  4194264  da1p1  freebsd-zfs  (4.0G)"
	labels := "       40  4194264     1  tank-0  (4.0G)"
	c := classifyWith(Disk{Name: "da1", MediasizeBytes: 4294967296, Sectorsize: 512},
		"", nil, "", nil, testProbe(gpart, labels, "/dev/da1p1: data", true))
	if c.State != StateEmptyZFSPartition {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
	if len(c.Partitions) != 1 || c.Partitions[0].Label != "tank-0" || c.Partitions[0].Size != 4194264*512 {
		t.Fatalf("partitions=%+v", c.Partitions)
	}
}

func TestClassifyZFSPartitionWithData(t *testing.T) {
	gpart := "=>      40  4194264  da1  GPT  (4.0G)\n\t40  4194264  da1p1  freebsd-zfs  (4.0G)"
	labels := "       40  4194264     1  tank-0  (4.0G)"
	c := classifyWith(Disk{Name: "da1", MediasizeBytes: 4294967296, Sectorsize: 512},
		"", nil, "", nil, testProbe(gpart, labels, "/dev/da1p1: data", false))
	if c.State != StateForeignFS {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
}

func TestClassifyBootDisk(t *testing.T) {
	gpart := "=>      40  4194264  da0  GPT  (4.0G)\n" +
		"\t40  1024  1  efi  (512K)\n" +
		"\t1064  2048  2  freebsd-boot  (1.0M)\n" +
		"\t3112  4191192  3  freebsd-zfs  (2.0G)"
	labels := "       40  1024     1  efi0  (512K)\n     1064  2048     2  boot0  (1.0M)\n" +
		"     3112  4191192     3  nasos  (2.0G)"
	c := classifyWith(Disk{Name: "da0", MediasizeBytes: 4294967296, Sectorsize: 512},
		"", nil, "", nil, testProbe(gpart, labels, "", true))
	if c.State != StateBoot {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
}

func TestClassifyPoolMember(t *testing.T) {
	status := "  pool: tank\n state: ONLINE\nconfig:\n\n\tNAME             STATE\n\ttank             ONLINE\n\t  /dev/gpt/tank-0  ONLINE"
	c := classifyWith(Disk{Name: "da1", Label: "tank-0", MediasizeBytes: 4294967296, Sectorsize: 512},
		"", nil, status, nil, testProbe("", "", "", false))
	if c.State != StateZFSMember {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
}

func TestClassifyImportablePool(t *testing.T) {
	importOut := "   pool: tank\n     id: 1234\n  state: ONLINE\n action: The pool can be imported using its name or numeric identifier.\n config:\n\n\ttank             ONLINE\n\t  /dev/gpt/tank-0  ONLINE"
	c := classifyWith(Disk{Name: "da1", Label: "tank-0", MediasizeBytes: 4294967296, Sectorsize: 512},
		importOut, nil, "", nil, testProbe("", "", "", false))
	if c.State != StateImportablePool {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
}

func TestClassifyNoGPTDoesNotParseErrorMessage(t *testing.T) {
	probe := testProbe("gpart: No such geom: da2.", "", "/dev/da2: data", true)
	probe.partitions = func(string) (string, error) { return "gpart: No such geom: da2.", errNotFound }
	c := classifyWith(Disk{Name: "da2", MediasizeBytes: 1073741824, Sectorsize: 512},
		"no pools available", errNotFound, "no pools available", errNotFound, probe)
	if c.State != StateEmpty {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
	if len(c.Partitions) != 0 {
		t.Fatalf("le message d'erreur gpart a été pris pour une partition: %+v", c.Partitions)
	}
}

func TestClassifyZFSUnavailableIsConservative(t *testing.T) {
	c := classifyWith(Disk{Name: "da1"}, "", errNotFound, "", errNotFound,
		testProbe("", "", "", false))
	if c.State != StateUnknown {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
}

func TestClassifyNoPoolsAvailableIsNotAnError(t *testing.T) {
	gpart := "=>      40  4194264  da1  GPT  (4.0G)\n\t40  4194264    -  free  -  (4.0G)"
	c := classifyWith(Disk{Name: "da1", MediasizeBytes: 4294967296, Sectorsize: 512},
		"no pools available", errNotFound, "no pools available", errNotFound,
		testProbe(gpart, "", "", false))
	if c.State != StateEmpty {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
}

func TestUnlabeledPartition(t *testing.T) {
	gpart := "=>      40  4194264  da1  GPT  (4.0G)\n\t40  4194264  da1p1  freebsd-zfs  (4.0G)"
	labels := "       40  4194264     1  -  (4.0G)"
	probe := testProbe(gpart, labels, "/dev/da1p1: data", true)
	c := classifyWith(Disk{Name: "da1", MediasizeBytes: 4294967296, Sectorsize: 512},
		"", nil, "", nil, probe)
	if c.State != StateEmptyZFSPartition {
		t.Fatalf("état=%s reason=%s", c.State, c.Reason)
	}
	if len(c.Partitions) != 1 || c.Partitions[0].Label != "" {
		t.Fatalf("partitions=%+v", c.Partitions)
	}
	label, commands, err := planDiskLabel(c, "tank-0", map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if label != "tank-0" {
		t.Fatalf("label=%q", label)
	}
	want := "gpart modify -i 1 -l tank-0 /dev/da1"
	if len(commands) != 1 || strings.Join(commands[0], " ") != want {
		t.Fatalf("commands=%v", commands)
	}
}

func TestPartLabelIgnoresDash(t *testing.T) {
	if got := partLabel("       40  4194264     1  -  (4.0G)"); got != "" {
		t.Fatalf("label=%q", got)
	}
	if _, got := parseLabelLine("       40  4194264     1  -  (4.0G)"); got != "" {
		t.Fatalf("parseLabelLine=%q", got)
	}
}

func TestExactDeviceRefDoesNotMatchSubstring(t *testing.T) {
	out := "\t  /dev/da10  ONLINE\n\t  gpt/da1-old  ONLINE"
	if exactDeviceRef(out, "da1") {
		t.Fatal("da1 ne doit pas correspondre à da10")
	}
	if !exactDeviceRef(out, "da10") {
		t.Fatal("da10 doit correspondre")
	}
}

func TestFingerprintChangesWithState(t *testing.T) {
	d := Disk{Name: "da1", Mediasize: "4.0G", MediasizeBytes: 4294967296, Sectorsize: 512}
	a := fingerprint(d, "gpart A", "", "")
	b := fingerprint(d, "gpart B", "", "")
	if a == b {
		t.Fatal("un changement de table GPT doit changer l'empreinte")
	}
}

func TestConfirmationStoreSingleUse(t *testing.T) {
	store := NewConfirmationStore(time.Minute)
	now := time.Now()
	store.now = func() time.Time { return now }
	plan := Plan{Kind: "dataset_delete", Target: "tank/data", Command: []string{"zfs destroy tank/data"}}
	token, _ := store.Issue(plan)
	if token == "" {
		t.Fatal("jeton vide")
	}
	stored, ok := store.Peek(token)
	if !ok || stored.Target != "tank/data" {
		t.Fatalf("peek=%+v ok=%v", stored, ok)
	}
	other := Plan{Kind: "dataset_delete", Target: "tank/other", Command: []string{"zfs destroy tank/other"}}
	if err := store.Consume(token, other); err == nil {
		t.Fatal("un jeton ne doit pas valider une autre cible")
	}
	if err := store.Consume(token, plan); err != nil {
		t.Fatalf("consommation: %v", err)
	}
	if _, ok := store.Peek(token); ok {
		t.Fatal("le jeton doit être à usage unique")
	}
	if err := store.Consume(token, plan); err == nil {
		t.Fatal("le jeton consommé doit être refusé")
	}
}

func TestConfirmationStoreExpiry(t *testing.T) {
	store := NewConfirmationStore(time.Minute)
	now := time.Now()
	store.now = func() time.Time { return now }
	plan := Plan{Kind: "snapshot_delete", Target: "tank/data@t1"}
	token, _ := store.Issue(plan)
	now = now.Add(2 * time.Minute)
	if _, ok := store.Peek(token); ok {
		t.Fatal("le jeton doit expirer")
	}
}

func TestPlanFingerprintTracksStorageState(t *testing.T) {
	base := Plan{Kind: "pool_tool", Target: "tank", State: "state A"}
	changed := base
	changed.State = "state B"
	if base.Fingerprint() == changed.Fingerprint() {
		t.Fatal("un changement d'état doit changer l'empreinte du plan")
	}
}

func TestParsePartitionsSkipsFreeSpace(t *testing.T) {
	gpart := "=>      40  4194264  da1  GPT  (4.0G)\n" +
		"\t40  4194264  da1p1  freebsd-zfs  (4.0G)\n" +
		"\t40  2097152    -  free  -  (1.0G)"
	labels := "       40  4194264     1  tank-0  (4.0G)"
	parts := parsePartitions(gpart, labels)
	if len(parts) != 1 || parts[0].Provider != "da1p1" || parts[0].Label != "tank-0" {
		t.Fatalf("parts=%+v", parts)
	}
	if parts[0].Type != "freebsd-zfs" {
		t.Fatalf("type=%q", parts[0].Type)
	}
}
