package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
)

func accountValues(m map[string]any) values { return values{m: m} }

func TestParseAccountUser(t *testing.T) {
	v := accountValues(map[string]any{
		"name": "alice", "uid": "2101", "gid": "2100",
		"home": "/mnt/zdata/data/users/alice", "sftp": "on", "smb": "1",
	})
	u, err := parseAccountUser(v)
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != "alice" || u.UID != 2101 || u.GID != 2100 || !u.SFTP || !u.SMB {
		t.Fatalf("user=%+v", u)
	}

	for _, bad := range []map[string]any{
		{"name": "Alice", "uid": "1", "gid": "1", "home": "/mnt/a"},
		{"name": "alice", "gid": "1", "home": "/mnt/a"},
		{"name": "alice", "uid": "1", "gid": "1"},
		{"name": "alice", "uid": "0", "gid": "1", "home": "/mnt/a"},
	} {
		if _, err := parseAccountUser(accountValues(bad)); err == nil {
			t.Fatalf("valeurs acceptées à tort: %v", bad)
		}
	}
}

func TestAccountUserCRUD(t *testing.T) {
	c := &config.Config{}
	alice := config.AccountUser{Name: "alice", UID: 2101, GID: 2100, Home: "/mnt/a", SFTP: true, PasswordHash: "$6$abc"}
	bob := config.AccountUser{Name: "bob", UID: 2102, GID: 2100, Home: "/mnt/b"}
	if err := addAccountUser(c, alice); err != nil {
		t.Fatal(err)
	}
	if err := addAccountUser(c, bob); err != nil {
		t.Fatal(err)
	}
	if err := addAccountUser(c, alice); err == nil {
		t.Fatal("doublon accepté")
	}
	if err := addAccountUser(c, config.AccountUser{Name: "carol", UID: 2101, GID: 2100, Home: "/mnt/c"}); err == nil {
		t.Fatal("UID dupliqué accepté")
	}

	bob.SMB = true
	if err := updateAccountUser(c, "bob", bob); err != nil {
		t.Fatal(err)
	}
	if !c.Accounts.Users[1].SMB {
		t.Fatal("mise à jour perdue")
	}
	// Le formulaire d'édition ne transporte pas le hash : il doit survivre.
	alice.Home = "/mnt/a2"
	alice.PasswordHash = ""
	if err := updateAccountUser(c, "alice", alice); err != nil {
		t.Fatal(err)
	}
	if c.Accounts.Users[0].PasswordHash != "$6$abc" {
		t.Fatalf("hash perdu: %+v", c.Accounts.Users[0])
	}
	if err := updateAccountUser(c, "bob", config.AccountUser{Name: "bobby", UID: 2102, GID: 2100, Home: "/mnt/b"}); err == nil {
		t.Fatal("renommage accepté")
	}
	if err := updateAccountUser(c, "bob", config.AccountUser{Name: "bob", UID: 2101, GID: 2100, Home: "/mnt/b"}); err == nil {
		t.Fatal("UID dupliqué accepté à la mise à jour")
	}

	removeAccountUser(c, "alice")
	if len(c.Accounts.Users) != 1 || c.Accounts.Users[0].Name != "bob" {
		t.Fatalf("users=%+v", c.Accounts.Users)
	}
}

func TestAccountsGetEmptyUsersIsArray(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.json")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	apiAccountsGet(cfg)(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"users":[]`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAccountsGetHidesPasswordHash(t *testing.T) {
	c := config.Default()
	c.Accounts = config.Accounts{
		Group: "nasusers", GID: 2000, SFTPGroup: "sftp", SFTPGID: 2001,
		Users: []config.AccountUser{{Name: "alice", UID: 2101, GID: 2000, Home: "/mnt/a", PasswordHash: "$6$secret"}},
	}
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfg, data, 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	apiAccountsGet(cfg)(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, "password_hash") || strings.Contains(body, "$6$secret") {
		t.Fatalf("hash exposé: code=%d body=%s", rec.Code, body)
	}
}

func TestAccountsTemplateRenders(t *testing.T) {
	data := struct {
		Accounts  config.Accounts
		HostPaths []string
		Message   string
	}{
		Accounts: config.Accounts{
			Group: "nasusers", GID: 2000, SFTPGroup: "sftp", SFTPGID: 2001,
			Users: []config.AccountUser{{Name: "alice", UID: 2101, GID: 2000, Home: "/mnt/zdata/data/users/alice", SFTP: true, SMB: true}},
		},
		HostPaths: []string{"/mnt/zdata/data"},
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "accounts.html", data); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"alice", "nasusers", "dir-picker", "/api/v1/accounts/users/alice"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("%q absent du rendu", want)
		}
	}
}

func TestUpdateAccountGroups(t *testing.T) {
	c := &config.Config{}
	c.Accounts = config.Accounts{
		Group: "nasusers", GID: 2100, SFTPGroup: "sftp", SFTPGID: 2101,
		Users: []config.AccountUser{
			{Name: "alice", UID: 3001, GID: 2100, Home: "/mnt/a"},
			{Name: "bob", UID: 3002, GID: 2101, Home: "/mnt/b"},
		},
	}
	if err := updateAccountGroups(c, "nas", 3100, "sftponly", 3101); err != nil {
		t.Fatal(err)
	}
	if c.Accounts.Group != "nas" || c.Accounts.GID != 3100 || c.Accounts.SFTPGroup != "sftponly" || c.Accounts.SFTPGID != 3101 {
		t.Fatalf("groups=%+v", c.Accounts)
	}
	if c.Accounts.Users[0].GID != 3100 || c.Accounts.Users[1].GID != 3101 {
		t.Fatalf("users=%+v", c.Accounts.Users)
	}
	if err := updateAccountGroups(c, "same", 1, "same", 2); err == nil {
		t.Fatal("groupes identiques acceptés")
	}
	if err := updateAccountGroups(c, "Bad Name", 1, "sftp", 2); err == nil {
		t.Fatal("nom invalide accepté")
	}
	if !strings.Contains(c.Accounts.Group, "nas") {
		t.Fatalf("état modifié par une requête invalide: %+v", c.Accounts)
	}
}
