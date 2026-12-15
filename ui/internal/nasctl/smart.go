package nasctl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/zfs"
)

// SmartState est l'instantané écrit par nasctl smart-check et lu par l'UI.
type SmartState struct {
	CheckedAt time.Time        `json:"checked_at"`
	Disks     []zfs.SmartDisk  `json:"disks"`
	Alerts    []zfs.SmartAlert `json:"alerts"`
}

func smartStatePath() string {
	if p := os.Getenv("NAS_SMART_STATE"); p != "" {
		return p
	}
	return "/var/db/nas/smart.json"
}

func smartLogPath() string {
	if p := os.Getenv("NAS_SMART_LOG"); p != "" {
		return p
	}
	return "/var/log/nas-smart.log"
}

// ReadSmartState lit l'état courant ; un fichier absent n'est pas une erreur.
func ReadSmartState() (SmartState, error) {
	var st SmartState
	data, err := os.ReadFile(smartStatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	err = json.Unmarshal(data, &st)
	return st, err
}

// SmartCheck est la commande cron : applique l'intervalle configuré sauf --now.
func SmartCheck(args []string, cfgPath string) error {
	force := false
	for _, a := range args {
		if a == "--now" {
			force = true
		}
	}
	_, err := SmartRun(cfgPath, force)
	return err
}

// SmartRun exécute un contrôle SMART, journalise les nouvelles alertes, appelle
// le webhook configuré et écrit l'état. Utilisé par le cron et par l'API.
func SmartRun(cfgPath string, force bool) (SmartState, error) {
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return SmartState{}, err
	}
	if !c.System.Smart.Enabled && !force {
		return ReadSmartState()
	}
	prev, _ := ReadSmartState()
	if !force && !prev.CheckedAt.IsZero() &&
		time.Since(prev.CheckedAt) < time.Duration(c.System.Smart.EffectiveEveryHours())*time.Hour {
		return prev, nil
	}

	disks := zfs.CheckSmart(c.System.Smart.EffectiveWarningTemp(), c.System.Smart.EffectiveCriticalTemp())
	var alerts []zfs.SmartAlert
	for _, d := range disks {
		alerts = append(alerts, d.Alerts...)
	}
	st := SmartState{CheckedAt: time.Now().UTC(), Disks: disks, Alerts: alerts}

	fresh := newSmartAlerts(prev.Alerts, alerts)
	if len(fresh) > 0 {
		if err := appendSmartLog(fresh); err != nil {
			fmt.Fprintf(os.Stderr, "nasctl: journal SMART: %v\n", err)
		}
		if c.System.Smart.Webhook != "" {
			if err := NotifySmartWebhook(c.System.Smart.Webhook, fresh); err != nil {
				fmt.Fprintf(os.Stderr, "nasctl: webhook SMART: %v\n", err)
			}
		}
	}
	if err := writeSmartState(st); err != nil {
		return st, err
	}
	for _, a := range alerts {
		fmt.Printf("%s: [%s] %s\n", a.Device, a.Severity, a.Message)
	}
	return st, nil
}

// newSmartAlerts renvoie les alertes absentes de l'état précédent (clé
// device+code) : le cron ne doit pas spammer le journal ni le webhook.
func newSmartAlerts(prev, all []zfs.SmartAlert) []zfs.SmartAlert {
	seen := map[string]bool{}
	for _, a := range prev {
		seen[a.Device+"|"+a.Code] = true
	}
	var fresh []zfs.SmartAlert
	for _, a := range all {
		if !seen[a.Device+"|"+a.Code] {
			fresh = append(fresh, a)
		}
	}
	return fresh
}

func appendSmartLog(alerts []zfs.SmartAlert) error {
	if err := os.MkdirAll(filepath.Dir(smartLogPath()), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(smartLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, a := range alerts {
		line := fmt.Sprintf("%s device=%s severity=%s code=%s %s\n",
			time.Now().UTC().Format(time.RFC3339), a.Device, a.Severity, a.Code, a.Message)
		if _, err := f.WriteString(line); err != nil {
			return err
		}
	}
	return nil
}

func writeSmartState(st SmartState) error {
	if err := os.MkdirAll(filepath.Dir(smartStatePath()), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := smartStatePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, smartStatePath())
}

// NotifySmartWebhook poste les nouvelles alertes en JSON sur l'URL configurée.
func NotifySmartWebhook(url string, alerts []zfs.SmartAlert) error {
	host, _ := os.Hostname()
	payload := map[string]any{
		"hostname": host,
		"time":     time.Now().UTC().Format(time.RFC3339),
		"alerts":   alerts,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook: HTTP %d", resp.StatusCode)
	}
	return nil
}

// SmartdAlert traduit l'appel smartd -M exec en alerte persistée. Le message
// et le type viennent des variables SMARTD_* posées par smartd.
func SmartdAlert(cfgPath string) error {
	a := SmartdAlertFromEnv(os.Getenv)
	if a.Code == "" {
		return nil // pas une alerte exploitable
	}
	c, err := config.LoadOrDefault(cfgPath)
	if err != nil {
		return err
	}
	st, err := ReadSmartState()
	if err != nil {
		return err
	}
	if hasSmartAlert(st.Alerts, a) {
		return nil // smartd peut répéter la même alerte
	}
	st.Alerts = append(st.Alerts, a)
	for i := range st.Disks {
		if st.Disks[i].Disk == a.Device {
			st.Disks[i].Alerts = append(st.Disks[i].Alerts, a)
		}
	}
	if err := writeSmartState(st); err != nil {
		return err
	}
	if err := appendSmartLog([]zfs.SmartAlert{a}); err != nil {
		fmt.Fprintf(os.Stderr, "nasctl: journal SMART: %v\n", err)
	}
	if c.System.Smart.Webhook != "" {
		if err := NotifySmartWebhook(c.System.Smart.Webhook, []zfs.SmartAlert{a}); err != nil {
			fmt.Fprintf(os.Stderr, "nasctl: webhook SMART: %v\n", err)
		}
	}
	return nil
}

// SmartdAlertFromEnv construit l'alerte à partir des variables SMARTD_*.
// Isolé pour être testable sans smartd.
func SmartdAlertFromEnv(get func(string) string) zfs.SmartAlert {
	device := strings.TrimPrefix(strings.TrimSpace(get("SMARTD_DEVICE")), "/dev/")
	failType := strings.TrimSpace(get("SMARTD_FAILTYPE"))
	message := strings.TrimSpace(get("SMARTD_MESSAGE"))
	if device == "" {
		return zfs.SmartAlert{}
	}
	severity := "warning"
	switch strings.ToLower(failType) {
	case "currentpendingsector", "offlineuncorrectablesector", "failedopen", "health", "mediaerrors":
		severity = "critical"
	}
	lower := strings.ToLower(message)
	if strings.Contains(lower, "critical") && strings.Contains(lower, "temperature") {
		severity = "critical"
	}
	if message == "" {
		message = "alerte smartd"
	}
	return zfs.SmartAlert{Device: device, Severity: severity,
		Code: "smartd-" + smartdCode(failType), Message: message}
}

func smartdCode(failType string) string {
	failType = strings.ToLower(strings.TrimSpace(failType))
	if failType == "" {
		return "alert"
	}
	var b strings.Builder
	for _, r := range failType {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func hasSmartAlert(alerts []zfs.SmartAlert, a zfs.SmartAlert) bool {
	for _, x := range alerts {
		if x.Device == a.Device && x.Code == a.Code {
			return true
		}
	}
	return false
}
