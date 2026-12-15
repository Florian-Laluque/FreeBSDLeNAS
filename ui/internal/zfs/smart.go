package zfs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// SmartDisk résume l'état SMART d'un disque. Les champs sont volontairement
// plats : ils sont sérialisés dans /var/db/nas/smart.json et affichés par l'UI.
type SmartDisk struct {
	Disk        string       `json:"disk"`
	Model       string       `json:"model,omitempty"`
	Serial      string       `json:"serial,omitempty"`
	Supported   bool         `json:"supported"`
	Health      string       `json:"health"`
	Temperature int          `json:"temperature,omitempty"`
	Attributes  SmartAttrs   `json:"attributes"`
	AttrsText   string       `json:"attrs_text,omitempty"`
	Error       string       `json:"error,omitempty"`
	Alerts      []SmartAlert `json:"alerts,omitempty"`
}

// SmartAttrs regroupe les compteurs ATA/NVMe qui comptent pour une alerte.
type SmartAttrs struct {
	Reallocated          int64 `json:"reallocated,omitempty"`
	Pending              int64 `json:"pending,omitempty"`
	OfflineUncorrectable int64 `json:"offline_uncorrectable,omitempty"`
	CRC                  int64 `json:"crc,omitempty"`
	MediaErrors          int64 `json:"media_errors,omitempty"`
	PercentageUsed       int64 `json:"percentage_used,omitempty"`
}

// SmartAlert est une alerte élémentaire, dédupliquée par (device, code).
type SmartAlert struct {
	Device   string `json:"device"`
	Severity string `json:"severity"` // warning | critical
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type smartctlJSON struct {
	ModelName    string `json:"model_name"`
	SerialNumber string `json:"serial_number"`
	SmartStatus  struct {
		Passed *bool `json:"passed"`
	} `json:"smart_status"`
	Temperature struct {
		Current int `json:"current"`
	} `json:"temperature"`
	ATASmartAttributes struct {
		Table []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
			Raw  struct {
				Value int64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMeLog struct {
		CriticalWarning int   `json:"critical_warning"`
		Temperature     int   `json:"temperature"`
		MediaErrors     int64 `json:"media_errors"`
		PercentageUsed  int64 `json:"percentage_used"`
	} `json:"nvme_smart_health_information_log"`
	Messages []struct {
		String string `json:"string"`
	} `json:"messages"`
}

// smartctlPath : smartmontools est dans /usr/local/sbin, absent du PATH des
// scripts rc.d et du démon UI.
func smartctlPath() string {
	for _, p := range []string{"/usr/local/sbin/smartctl", "/usr/local/bin/smartctl"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "smartctl"
}

// smartctlDisk interroge smartctl en JSON avec un délai court : un disque qui
// ne répond pas ne doit pas bloquer le cron ni l'UI.
func smartctlDisk(disk string) (smartctlJSON, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, smartctlPath(), "-H", "-A", "-j", "/dev/"+disk).Output()
	if len(out) == 0 {
		return smartctlJSON{}, fmt.Errorf("smartctl: %v", err)
	}
	var data smartctlJSON
	if uerr := json.Unmarshal(out, &data); uerr != nil {
		return smartctlJSON{}, fmt.Errorf("sortie smartctl illisible: %w", uerr)
	}
	return data, nil
}

// CheckSmart interroge chaque disque et évalue les seuils. Les erreurs smartctl
// (disque virtuel, USB sans SMART) sont conservées dans Supported=false.
func CheckSmart(warningTemp, criticalTemp int) []SmartDisk {
	disks, err := ClassifyAll()
	if err != nil {
		return nil
	}
	res := make([]SmartDisk, 0, len(disks))
	for _, d := range disks {
		res = append(res, checkOneSmart(d.Name, warningTemp, criticalTemp))
	}
	return res
}

func checkOneSmart(disk string, warningTemp, criticalTemp int) SmartDisk {
	sd := SmartDisk{Disk: disk, Health: "—"}
	data, err := smartctlDisk(disk)
	if err != nil {
		sd.Error = err.Error()
		return sd
	}
	sd.Model = data.ModelName
	sd.Serial = data.SerialNumber
	// SMART indisponible (disque virtuel, USB) : smartctl renvoie un JSON
	// avec des messages mais aucune donnée de santé.
	sd.Supported = data.SmartStatus.Passed != nil || data.Temperature.Current > 0 ||
		len(data.ATASmartAttributes.Table) > 0 || data.NVMeLog.CriticalWarning != 0 ||
		data.NVMeLog.Temperature > 0
	if !sd.Supported {
		if len(data.Messages) > 0 {
			sd.Error = data.Messages[0].String
		} else {
			sd.Error = "SMART indisponible"
		}
		sd.Alerts = EvaluateSmart(sd, warningTemp, criticalTemp)
		return sd
	}
	if data.SmartStatus.Passed != nil {
		if *data.SmartStatus.Passed {
			sd.Health = "PASSED"
		} else {
			sd.Health = "FAILED"
		}
	}
	sd.Temperature = data.Temperature.Current
	if sd.Temperature == 0 {
		sd.Temperature = data.NVMeLog.Temperature
	}
	for _, a := range data.ATASmartAttributes.Table {
		switch a.ID {
		case 5:
			sd.Attributes.Reallocated = a.Raw.Value
		case 197:
			sd.Attributes.Pending = a.Raw.Value
		case 198:
			sd.Attributes.OfflineUncorrectable = a.Raw.Value
		case 199:
			sd.Attributes.CRC = a.Raw.Value
		}
	}
	sd.Attributes.MediaErrors = data.NVMeLog.MediaErrors
	sd.Attributes.PercentageUsed = data.NVMeLog.PercentageUsed
	sd.AttrsText = SmartAttrText(sd.Attributes)
	sd.Alerts = EvaluateSmart(sd, warningTemp, criticalTemp)
	return sd
}

// EvaluateSmart applique les seuils et renvoie les alertes du disque.
func EvaluateSmart(d SmartDisk, warningTemp, criticalTemp int) []SmartAlert {
	var alerts []SmartAlert
	add := func(sev, code, msg string) {
		alerts = append(alerts, SmartAlert{Device: d.Disk, Severity: sev, Code: code, Message: msg})
	}
	if d.Health == "FAILED" {
		add("critical", "health", "SMART: auto-test de santé en échec")
	}
	if d.Attributes.Pending > 0 {
		add("critical", "pending", fmt.Sprintf("%d secteur(s) en attente de réallocation", d.Attributes.Pending))
	}
	if d.Attributes.OfflineUncorrectable > 0 {
		add("critical", "offline_uncorrectable", fmt.Sprintf("%d secteur(s) illisible(s) hors ligne", d.Attributes.OfflineUncorrectable))
	}
	if d.Attributes.Reallocated > 0 {
		add("warning", "reallocated", fmt.Sprintf("%d secteur(s) réalloué(s)", d.Attributes.Reallocated))
	}
	if d.Attributes.CRC > 0 {
		add("warning", "crc", fmt.Sprintf("%d erreur(s) CRC (câble/port)", d.Attributes.CRC))
	}
	if d.Attributes.MediaErrors > 0 {
		add("critical", "media_errors", fmt.Sprintf("%d erreur(s) média NVMe", d.Attributes.MediaErrors))
	}
	if d.Attributes.PercentageUsed >= 90 {
		add("warning", "wear", fmt.Sprintf("usure NVMe à %d %%", d.Attributes.PercentageUsed))
	}
	if d.Temperature > 0 && criticalTemp > 0 && d.Temperature >= criticalTemp {
		add("critical", "temperature", fmt.Sprintf("température %d °C (seuil critique %d °C)", d.Temperature, criticalTemp))
	} else if d.Temperature > 0 && warningTemp > 0 && d.Temperature >= warningTemp {
		add("warning", "temperature", fmt.Sprintf("température %d °C (seuil %d °C)", d.Temperature, warningTemp))
	}
	return alerts
}

// SmartAttrText rend les compteurs lisibles pour l'UI.
func SmartAttrText(a SmartAttrs) string {
	parts := make([]string, 0, 5)
	appendIf := func(v int64, label string) {
		if v > 0 {
			parts = append(parts, label+" "+strconv.FormatInt(v, 10))
		}
	}
	appendIf(a.Reallocated, "réalloués")
	appendIf(a.Pending, "en attente")
	appendIf(a.OfflineUncorrectable, "illisibles")
	appendIf(a.CRC, "CRC")
	appendIf(a.MediaErrors, "média")
	appendIf(a.PercentageUsed, "usure %")
	if len(parts) == 0 {
		return "—"
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += ", " + p
	}
	return out
}
