package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/nasctl"
)

// registerSlotsAPI expose l'état des slots système A/B, la bascule bootme,
// le rollback et l'écriture d'une image d'update sur le slot inactif.
func registerSlotsAPI(mux *http.ServeMux, cfgPath string) {
	mux.HandleFunc("GET /api/v1/system/slots", func(w http.ResponseWriter, r *http.Request) {
		active, slots, err := nasctl.SlotsInfo()
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"active": active, "slots": slots})
	})
	mux.HandleFunc("POST /api/v1/system/slots/switch", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/system/slots", err)
			return
		}
		if err := nasctl.SlotsSwitch([]string{strings.TrimSpace(v.Get("slot"))}); err != nil {
			apiFail(w, r, isJSON, "/system/slots", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/slots", map[string]any{"switched": v.Get("slot")})
	})
	mux.HandleFunc("POST /api/v1/system/slots/rollback", func(w http.ResponseWriter, r *http.Request) {
		_, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/system/slots", err)
			return
		}
		if err := nasctl.SlotsRollback(nil); err != nil {
			apiFail(w, r, isJSON, "/system/slots", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/slots", map[string]any{"rollback": true})
	})
	mux.HandleFunc("POST /api/v1/system/slots/update", func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/system/slots", err)
			return
		}
		path := strings.TrimSpace(v.Get("path"))
		if !strings.HasPrefix(path, "/mnt/") || strings.Contains(path, "..") {
			apiFail(w, r, isJSON, "/system/slots", i18n.Errorf("chemin d'image invalide: %q (attendu sous /mnt)", path))
			return
		}
		args := []string{path}
		if v.Bool("activate") {
			args = append(args, "--activate")
		}
		if err := nasctl.SlotsUpdate(args); err != nil {
			apiFail(w, r, isJSON, "/system/slots", err)
			return
		}
		apiWrite(w, r, isJSON, "/system/slots", map[string]any{"updated": path, "activate": v.Bool("activate")})
	})
}
