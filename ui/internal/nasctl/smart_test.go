package nasctl

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/zfs"
)

func TestNewSmartAlerts(t *testing.T) {
	prev := []zfs.SmartAlert{{Device: "da1", Code: "reallocated", Severity: "warning"}}
	all := []zfs.SmartAlert{
		{Device: "da1", Code: "reallocated", Severity: "warning"},
		{Device: "da1", Code: "temperature", Severity: "warning"},
		{Device: "da2", Code: "health", Severity: "critical"},
	}
	fresh := newSmartAlerts(prev, all)
	if len(fresh) != 2 {
		t.Fatalf("attendu 2 nouvelles alertes, obtenu %d: %+v", len(fresh), fresh)
	}
}

func TestNotifySmartWebhook(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("requête inattendue: %s %s", r.Method, r.Header.Get("Content-Type"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	alerts := []zfs.SmartAlert{{Device: "da1", Code: "health", Severity: "critical", Message: "test"}}
	if err := NotifySmartWebhook(srv.URL, alerts); err != nil {
		t.Fatal(err)
	}
	if got["hostname"] == nil {
		t.Fatalf("payload sans hostname: %+v", got)
	}
	list, _ := got["alerts"].([]any)
	if len(list) != 1 {
		t.Fatalf("alertes absentes du webhook: %+v", got)
	}
}

func TestSmartStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NAS_SMART_STATE", dir+"/smart.json")
	st := SmartState{Disks: []zfs.SmartDisk{{Disk: "da1", Health: "PASSED"}},
		Alerts: []zfs.SmartAlert{{Device: "da1", Code: "temperature", Severity: "warning"}}}
	if err := writeSmartState(st); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSmartState()
	if err != nil || len(got.Disks) != 1 || len(got.Alerts) != 1 {
		t.Fatalf("état relu: %+v %v", got, err)
	}
}

func TestSmartdAlertFromEnv(t *testing.T) {
	env := map[string]string{
		"SMARTD_DEVICE":   "/dev/da1",
		"SMARTD_FAILTYPE": "CurrentPendingSector",
		"SMARTD_MESSAGE":  "2 sectors currently unreadable (pending) to be remapped",
	}
	a := SmartdAlertFromEnv(func(k string) string { return env[k] })
	if a.Device != "da1" || a.Severity != "critical" || a.Code != "smartd-currentpendingsector" {
		t.Fatalf("alerte inattendue: %+v", a)
	}
	env = map[string]string{"SMARTD_DEVICE": "/dev/ada0", "SMARTD_FAILTYPE": "Temperature",
		"SMARTD_MESSAGE": "Temperature 52 Celsius reached warning limit"}
	a = SmartdAlertFromEnv(func(k string) string { return env[k] })
	if a.Severity != "warning" {
		t.Fatalf("température warning attendue: %+v", a)
	}
	env = map[string]string{"SMARTD_DEVICE": "/dev/ada0", "SMARTD_FAILTYPE": "Temperature",
		"SMARTD_MESSAGE": "Temperature 65 Celsius reached critical limit"}
	if a = SmartdAlertFromEnv(func(k string) string { return env[k] }); a.Severity != "critical" {
		t.Fatalf("température critique attendue: %+v", a)
	}
	if a = SmartdAlertFromEnv(func(string) string { return "" }); a.Code != "" {
		t.Fatalf("environnement vide: %+v", a)
	}
}

func TestRenderSmartd(t *testing.T) {
	c := &config.Config{}
	c.System.Smart = config.SmartConfig{Smartd: true, WarningTemp: 50, CriticalTemp: 60, SelfTest: "S/../.././02"}
	out := renderSmartd(c)
	for _, want := range []string{"DEVICESCAN", "-W 4,50,60", "-s S/../.././02", "nas-smartd-alert"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q absent de smartd.conf:\n%s", want, out)
		}
	}
	c.System.Smart.Smartd = false
	if strings.Contains(renderSmartd(c), "DEVICESCAN") {
		t.Fatal("DEVICESCAN rendu alors que smartd est désactivé")
	}
}
