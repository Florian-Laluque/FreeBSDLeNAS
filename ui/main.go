// nasctl — binaire Go unique : UI HTTPS/HTMX, apply-config et cfg-write.
package main

import (
	"fmt"
	"os"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/nasctl"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/web"
)

func usage() {
	fmt.Fprintln(os.Stderr, `usage: nasctl <commande> [options]

commandes:
  serve           sert l'UI HTTPS + HTMX
  apply-config    régénère les fichiers de service depuis config.json
  cfg-write       écrit config.json depuis stdin via le protocole sûr
  network-apply   applique IPv4/IPv6/DNS sur l'hôte
  accounts-apply  crée/met à jour les groupes et comptes système
  bastille-sync   écrit la configuration Bastille sur le pool de données
  bastille-start  prépare le réseau et démarre les jails
  bastille-stop   arrête les jails
  snapshots-auto  crée/élague les snapshots automatiques [--now]
  smart-check     contrôle SMART, alertes et webhook [--now]
  smartd-alert    reçoit les alertes de smartd (-M exec)
  vms-sync        écrit la configuration vm-bhyve sur le dataset
  slot-status     état des slots système A/B (bootme, version)
  slot-update     écrit une image d'update sur le slot inactif [--activate]
  slot-switch     choisit le slot à démarrer (a|b)
  slot-rollback   rebascule sur l'autre slot
  passwd          réinitialise le mot de passe admin (secours console)
  version         affiche la version du binaire`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cfgPath := os.Getenv("NAS_CONFIG")
	if cfgPath == "" {
		cfgPath = "/conf/config.json"
	}

	var err error
	switch os.Args[1] {
	case "serve":
		err = web.Serve(os.Args[2:], cfgPath)
	case "apply-config":
		err = nasctl.ApplyConfig(os.Args[2:], cfgPath)
	case "cfg-write":
		err = nasctl.CfgWrite(os.Args[2:], cfgPath)
	case "network-apply":
		err = nasctl.NetworkApply(cfgPath)
	case "accounts-apply":
		err = nasctl.AccountsApply(cfgPath)
	case "bastille-sync":
		err = nasctl.BastilleSync(cfgPath)
	case "bastille-start":
		err = nasctl.BastilleStart(cfgPath)
	case "bastille-stop":
		err = nasctl.BastilleStop(cfgPath)
	case "snapshots-auto":
		err = nasctl.SnapshotsAuto(os.Args[2:], cfgPath)
	case "smart-check":
		err = nasctl.SmartCheck(os.Args[2:], cfgPath)
	case "smartd-alert":
		err = nasctl.SmartdAlert(cfgPath)
	case "vms-sync":
		err = nasctl.VMsSync(cfgPath)
	case "slot-status":
		err = nasctl.SlotsStatus(os.Args[2:])
	case "slot-update":
		err = nasctl.SlotsUpdate(os.Args[2:])
	case "slot-switch":
		err = nasctl.SlotsSwitch(os.Args[2:])
	case "slot-rollback":
		err = nasctl.SlotsRollback(os.Args[2:])
	case "passwd":
		err = nasctl.Passwd(os.Args[2:], cfgPath)
	case "version":
		fmt.Println("FreeBSDLeNAS nasctl — squelette")
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "nasctl:", err)
		os.Exit(1)
	}
}
