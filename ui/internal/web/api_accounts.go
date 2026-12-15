package web

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/nasctl"
)

var accountNameRE = regexp.MustCompile(`^[a-z_][a-z0-9._-]{0,31}$`)

func parseAccountUser(v values) (config.AccountUser, error) {
	u := config.AccountUser{
		Name: strings.TrimSpace(v.Get("name")),
		Home: strings.TrimSpace(v.Get("home")),
		SFTP: v.Bool("sftp"),
		SMB:  v.Bool("smb"),
	}
	if !accountNameRE.MatchString(u.Name) {
		return u, i18n.Errorf("nom de compte invalide: %q", u.Name)
	}
	uid, err := parseOptionalInt(v, "uid")
	if err != nil || uid <= 0 {
		return u, i18n.Errorf("UID invalide")
	}
	gid, err := parseOptionalInt(v, "gid")
	if err != nil || gid <= 0 {
		return u, i18n.Errorf("GID invalide")
	}
	u.UID = uid
	u.GID = gid
	if u.Home == "" {
		return u, i18n.Errorf("home requis")
	}
	return u, nil
}

func addAccountUser(c *config.Config, u config.AccountUser) error {
	for _, existing := range c.Accounts.Users {
		if strings.EqualFold(existing.Name, u.Name) {
			return i18n.Errorf("compte déjà déclaré: %s", u.Name)
		}
		if existing.UID == u.UID {
			return i18n.Errorf("UID déjà utilisé: %d", u.UID)
		}
	}
	c.Accounts.Users = append(c.Accounts.Users, u)
	return nil
}

func updateAccountUser(c *config.Config, original string, u config.AccountUser) error {
	if !strings.EqualFold(original, u.Name) {
		return i18n.Errorf("renommage de compte non supporté")
	}
	idx := -1
	for i, existing := range c.Accounts.Users {
		if strings.EqualFold(existing.Name, original) {
			idx = i
			continue
		}
		if existing.UID == u.UID {
			return i18n.Errorf("UID déjà utilisé: %d", u.UID)
		}
	}
	if idx < 0 {
		return i18n.Errorf("compte inconnu: %s", original)
	}
	// Le formulaire d'édition ne transporte pas le hash : le conserver.
	if u.PasswordHash == "" {
		u.PasswordHash = c.Accounts.Users[idx].PasswordHash
	}
	c.Accounts.Users[idx] = u
	return nil
}

func removeAccountUser(c *config.Config, name string) {
	users := make([]config.AccountUser, 0, len(c.Accounts.Users))
	for _, u := range c.Accounts.Users {
		if !strings.EqualFold(u.Name, name) {
			users = append(users, u)
		}
	}
	c.Accounts.Users = users
}

func updateAccountGroups(c *config.Config, group string, gid int, sftpGroup string, sftpGID int) error {
	group = strings.TrimSpace(group)
	sftpGroup = strings.TrimSpace(sftpGroup)
	if !accountNameRE.MatchString(group) || !accountNameRE.MatchString(sftpGroup) {
		return i18n.Errorf("nom de groupe invalide")
	}
	if gid <= 0 || sftpGID <= 0 {
		return i18n.Errorf("GID invalide")
	}
	if gid == sftpGID || group == sftpGroup {
		return i18n.Errorf("les groupes principal et SFTP doivent être distincts")
	}
	oldGID := c.Accounts.GID
	oldSFTPGID := c.Accounts.SFTPGID
	c.Accounts.Group = group
	c.Accounts.GID = gid
	c.Accounts.SFTPGroup = sftpGroup
	c.Accounts.SFTPGID = sftpGID
	for i := range c.Accounts.Users {
		if c.Accounts.Users[i].GID == oldGID {
			c.Accounts.Users[i].GID = gid
		} else if c.Accounts.Users[i].GID == oldSFTPGID {
			c.Accounts.Users[i].GID = sftpGID
		}
	}
	return nil
}

func commitAccounts(cfgPath string, c *config.Config) error {
	if err := config.Validate(c); err != nil {
		return err
	}
	if err := saveConfig(cfgPath, c); err != nil {
		return err
	}
	if err := nasctl.AccountsApply(cfgPath); err != nil {
		return i18n.Errorf("configuration enregistrée, mais application des comptes échouée: %w", err)
	}
	return nil
}

func apiAccountsGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		a := c.Accounts
		a.Users = append([]config.AccountUser(nil), c.Accounts.Users...)
		if a.Users == nil {
			a.Users = []config.AccountUser{}
		}
		for i := range a.Users {
			a.Users[i].PasswordHash = ""
		}
		writeJSON(w, a)
	}
}

func apiAccountGroupsPut(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/accounts", i18n.Errorf("utiliser _method=PUT depuis un formulaire"))
			return
		}
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		gid, err := parseOptionalInt(v, "gid")
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		sftpGID, err := parseOptionalInt(v, "sftp_gid")
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		if err := updateAccountGroups(c, v.Get("group"), gid, v.Get("sftp_group"), sftpGID); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		if err := commitAccounts(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		apiWrite(w, r, isJSON, "/accounts", map[string]any{"groups": "updated"})
	}
}

func apiAccountUserCreate(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		u, err := parseAccountUser(v)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		if err := addAccountUser(c, u); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		if err := commitAccounts(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		apiWrite(w, r, isJSON, "/accounts", map[string]any{"created": u.Name})
	}
}

func apiAccountUserUpdate(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		u, err := parseAccountUser(v)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		original := r.PathValue("name")
		hadSMB := false
		for _, existing := range c.Accounts.Users {
			if strings.EqualFold(existing.Name, original) {
				hadSMB = existing.SMB
				break
			}
		}
		if err := updateAccountUser(c, original, u); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		if hadSMB && !u.SMB {
			if err := nasctl.DeleteSMBUser(u.Name); err != nil {
				apiFail(w, r, isJSON, "/accounts", err)
				return
			}
		}
		if err := commitAccounts(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		apiWrite(w, r, isJSON, "/accounts", map[string]any{"updated": u.Name})
	}
}

func apiAccountUserDelete(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		if !v.Bool("confirm") {
			apiFail(w, r, isJSON, "/accounts", i18n.Errorf("confirmation requise"))
			return
		}
		name := r.PathValue("name")
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		before := len(c.Accounts.Users)
		wasSMB := false
		for _, existing := range c.Accounts.Users {
			if strings.EqualFold(existing.Name, name) {
				wasSMB = existing.SMB
				break
			}
		}
		removeAccountUser(c, name)
		if len(c.Accounts.Users) == before {
			apiFail(w, r, isJSON, "/accounts", i18n.Errorf("compte inconnu: %s", name))
			return
		}
		if wasSMB {
			if err := nasctl.DeleteSMBUser(name); err != nil {
				apiFail(w, r, isJSON, "/accounts", err)
				return
			}
		}
		if err := commitAccounts(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		apiWrite(w, r, isJSON, "/accounts", map[string]any{"removed": name, "system_account_kept": true, "smb_removed": wasSMB})
	}
}

func apiAccountPassword(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		name := r.PathValue("name")
		password := v.Get("password")
		if len(password) < 8 {
			apiFail(w, r, isJSON, "/accounts", i18n.Errorf("mot de passe trop court (8 caractères minimum)"))
			return
		}
		if password != v.Get("confirm") {
			apiFail(w, r, isJSON, "/accounts", i18n.Errorf("les mots de passe ne correspondent pas"))
			return
		}
		hash, err := nasctl.SetAccountPassword(cfgPath, name, password)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		found := false
		smb := false
		for i := range c.Accounts.Users {
			if c.Accounts.Users[i].Name == name {
				c.Accounts.Users[i].PasswordHash = hash
				smb = c.Accounts.Users[i].SMB
				found = true
				break
			}
		}
		if !found {
			apiFail(w, r, isJSON, "/accounts", i18n.Errorf("compte inconnu: %s", name))
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/accounts", err)
			return
		}
		apiWrite(w, r, isJSON, "/accounts", map[string]any{"password": "updated", "smb": smb})
	}
}

func apiAccountsApply(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := nasctl.AccountsApply(cfgPath); err != nil {
			apiFail(w, r, isJSONRequest(r), "/accounts", err)
			return
		}
		apiWrite(w, r, isJSONRequest(r), "/accounts", map[string]any{"applied": true})
	}
}

func registerAccountsAPI(mux *http.ServeMux, cfgPath string) {
	mux.HandleFunc("GET /api/v1/accounts", apiAccountsGet(cfgPath))
	for _, method := range []string{"PUT", "POST"} {
		mux.HandleFunc(method+" /api/v1/accounts/groups", apiAccountGroupsPut(cfgPath))
	}
	mux.HandleFunc("POST /api/v1/accounts/users", apiAccountUserCreate(cfgPath))
	mux.HandleFunc("POST /api/v1/accounts/users/{name}/password", apiAccountPassword(cfgPath))
	mux.HandleFunc("PUT /api/v1/accounts/users/{name}", apiAccountUserUpdate(cfgPath))
	mux.HandleFunc("POST /api/v1/accounts/users/{name}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PostFormValue("_method") {
		case "PUT":
			apiAccountUserUpdate(cfgPath)(w, r)
		case "DELETE":
			apiAccountUserDelete(cfgPath)(w, r)
		default:
			apiFail(w, r, false, "/accounts", i18n.Errorf("utiliser _method=PUT ou _method=DELETE"))
		}
	})
	mux.HandleFunc("DELETE /api/v1/accounts/users/{name}", apiAccountUserDelete(cfgPath))
	mux.HandleFunc("POST /api/v1/accounts/apply", apiAccountsApply(cfgPath))
}
