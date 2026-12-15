package web

import (
	"net/http"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

func apiSMBGlobalGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, c.Services.SMB)
	}
}

func apiSMBGlobalPut(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/shares/smb", i18n.Errorf("utiliser _method=PUT depuis un formulaire"))
			return
		}
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb", err)
			return
		}
		global, err := parseSMBGlobal(v, c.Services.SMB)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb", err)
			return
		}
		global.Shares = c.Services.SMB.Shares
		c.Services.SMB = global
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb", err)
			return
		}
		if err := reloadSMB(c); err != nil {
			apiFailStatus(w, r, isJSON, "/shares/smb", http.StatusInternalServerError,
				i18n.Errorf("configuration enregistrée, mais Samba n'a pas redémarré: %w", err))
			return
		}
		apiWrite(w, r, isJSON, "/shares/smb", map[string]any{"smb": "updated"})
	}
}

func apiSMBShareGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		share, err := findSMBShare(c, r.PathValue("name"))
		if err != nil {
			jsonError(w, err, http.StatusNotFound)
			return
		}
		writeJSON(w, share)
	}
}

func apiSMBShareCreate(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		share, err := parseSMBShare(v, config.SMShare{})
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := addSMBShareFull(c, share); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := reloadSMB(c); err != nil {
			apiFailStatus(w, r, isJSON, "/shares/smb/shares", http.StatusInternalServerError,
				i18n.Errorf("partage enregistré, mais Samba n'a pas redémarré: %w", err))
			return
		}
		apiWrite(w, r, isJSON, "/shares/smb/shares", map[string]any{"created": share.Name})
	}
}

func apiSMBShareUpdate(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		original := r.PathValue("name")
		base, err := findSMBShare(c, original)
		if err != nil {
			apiFailStatus(w, r, isJSON, "/shares/smb/shares", http.StatusNotFound, err)
			return
		}
		share, err := parseSMBShare(v, base)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := updateSMBShare(c, original, share); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := reloadSMB(c); err != nil {
			apiFailStatus(w, r, isJSON, "/shares/smb/shares", http.StatusInternalServerError,
				i18n.Errorf("partage enregistré, mais Samba n'a pas redémarré: %w", err))
			return
		}
		apiWrite(w, r, isJSON, "/shares/smb/shares", map[string]any{"updated": share.Name})
	}
}

func apiSMBShareDelete(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		isJSON := isJSONRequest(r) || r.Method == http.MethodDelete
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		name := r.PathValue("name")
		if _, err := findSMBShare(c, name); err != nil {
			apiFailStatus(w, r, isJSON, "/shares/smb/shares", http.StatusNotFound, err)
			return
		}
		removeSMBShare(c, name)
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/shares/smb/shares", err)
			return
		}
		if err := reloadSMB(c); err != nil {
			apiFailStatus(w, r, isJSON, "/shares/smb/shares", http.StatusInternalServerError,
				i18n.Errorf("partage supprimé, mais Samba n'a pas redémarré: %w", err))
			return
		}
		apiWrite(w, r, isJSON, "/shares/smb/shares", map[string]any{"deleted": name})
	}
}

func apiSMBReload(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		if err := reloadSMB(c); err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"reloaded": true}})
	}
}
