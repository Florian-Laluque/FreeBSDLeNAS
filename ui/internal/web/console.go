package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/bastille"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

const consoleTicketTTL = 30 * time.Second
const consoleMaxSessions = 4
const consoleMaxDuration = 30 * time.Minute

var consoleSlots = make(chan struct{}, consoleMaxSessions)

// consoleTicket est une autorisation à usage unique, liée à la session, à la
// jail et à l'IP source.
type consoleTicket struct {
	Session string
	Jail    string
	Remote  string
	Expires time.Time
}

type consoleTicketStore struct {
	mu  sync.Mutex
	m   map[string]consoleTicket
	ttl time.Duration
}

func newConsoleTicketStore() *consoleTicketStore {
	return &consoleTicketStore{m: map[string]consoleTicket{}, ttl: consoleTicketTTL}
}

var consoleTickets = newConsoleTicketStore()

func (s *consoleTicketStore) Issue(session, jail, remote string) (string, time.Time) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	expires := time.Now().Add(s.ttl)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.m {
		if now.After(v.Expires) {
			delete(s.m, k)
		}
	}
	s.m[token] = consoleTicket{Session: session, Jail: jail, Remote: remote, Expires: expires}
	return token, expires
}

func (s *consoleTicketStore) Consume(token, session, jail, remote string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.m[token]
	if !ok {
		return i18n.Errorf("ticket inconnu ou déjà utilisé")
	}
	if time.Now().After(t.Expires) {
		delete(s.m, token)
		return i18n.Errorf("ticket expiré")
	}
	if t.Session != session || t.Jail != jail || t.Remote != remote {
		return i18n.Errorf("ticket invalide pour cette session, cette jail ou cette IP")
	}
	delete(s.m, token)
	return nil
}

type consoleAuditLogger struct {
	mu   sync.Mutex
	path string
}

func newConsoleAuditLogger() *consoleAuditLogger {
	path := os.Getenv("NAS_CONSOLE_LOG")
	if path == "" {
		path = "/var/log/nas-console.log"
	}
	return &consoleAuditLogger{path: path}
}

var consoleAudit = newConsoleAuditLogger()

func (a *consoleAuditLogger) Record(event, jail, remote, sessionHash string, err error) error {
	entry := map[string]any{
		"time":    time.Now().UTC().Format(time.RFC3339Nano),
		"event":   event,
		"jail":    jail,
		"remote":  remote,
		"session": sessionHash,
	}
	if err != nil {
		entry["error"] = err.Error()
	}
	b, _ := json.Marshal(entry)
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ferr := os.OpenFile(a.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if ferr != nil {
		return ferr
	}
	defer f.Close()
	if _, werr := f.Write(append(b, '\n')); werr != nil {
		return werr
	}
	return f.Sync()
}

func sessionHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func jailRunning(state string) bool {
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "UP", "RUNNING":
		return true
	default:
		return false
	}
}

func findJail(m *bastille.Manager, name string) (bastille.Jail, bool, error) {
	jails, err := m.ListJails()
	if err != nil {
		return bastille.Jail{}, false, err
	}
	for _, j := range jails {
		if strings.EqualFold(j.Name, name) {
			return j, true, nil
		}
	}
	return bastille.Jail{}, false, nil
}

func apiConsoleTicket(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, _, err := apiValues(r)
		if err != nil {
			jsonError(w, err, http.StatusBadRequest)
			return
		}
		if !v.Bool("confirm") {
			jsonError(w, i18n.Errorf("confirmation requise pour ouvrir une console"), http.StatusBadRequest)
			return
		}
		name := r.PathValue("name")
		if !jailTargetRE.MatchString(name) {
			jsonError(w, i18n.Errorf("nom de jail invalide: %q", name), http.StatusBadRequest)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		j, found, err := findJail(m, name)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		if !found {
			jsonError(w, i18n.Errorf("jail inconnue: %s", name), http.StatusNotFound)
			return
		}
		if !jailRunning(j.State) {
			jsonError(w, i18n.Errorf("la jail %s n'est pas démarrée", name), http.StatusConflict)
			return
		}
		sess := sessionToken(r)
		remote := remoteHost(r)
		ticket, expires := consoleTickets.Issue(sess, name, remote)
		if ticket == "" {
			jsonError(w, i18n.Errorf("impossible de générer le ticket console"), http.StatusInternalServerError)
			return
		}
		if err := consoleAudit.Record("ticket", name, remote, sessionHash(sess), nil); err != nil {
			jsonError(w, i18n.Errorf("audit console indisponible: %w", err), http.StatusInternalServerError)
			return
		}
		ws := "/api/v1/bastille/jails/" + url.PathEscape(name) + "/console?ticket=" + url.QueryEscape(ticket)
		writeJSON(w, map[string]any{
			"ok": true,
			"data": map[string]any{
				"ticket":     ticket,
				"expires_at": expires,
				"websocket":  ws,
			},
		})
	}
}

func consoleWSHandler(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !jailTargetRE.MatchString(name) {
			jsonError(w, i18n.Errorf("nom de jail invalide: %q", name), http.StatusBadRequest)
			return
		}
		// Le handshake WebSocket est un GET : le middleware ne vérifie pas
		// Origin pour les méthodes sûres. On le fait ici explicitement.
		if !sameOrigin(r) {
			jsonError(w, i18n.Errorf("origine de la requête refusée"), http.StatusForbidden)
			return
		}
		sess := sessionToken(r)
		remote := remoteHost(r)
		if err := consoleTickets.Consume(r.URL.Query().Get("ticket"), sess, name, remote); err != nil {
			_ = consoleAudit.Record("denied", name, remote, sessionHash(sess), err)
			jsonError(w, err, http.StatusForbidden)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		m, err := bastilleManager(c)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		j, found, err := findJail(m, name)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		if !found || !jailRunning(j.State) {
			jsonError(w, i18n.Errorf("jail %s non démarrée ou inconnue", name), http.StatusConflict)
			return
		}
		cmd, err := m.ConsoleCommand(name)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		ptmx, err := pty.Start(cmd)
		if err != nil {
			_ = consoleAudit.Record("error", name, remote, sessionHash(sess), err)
			jsonError(w, i18n.Errorf("démarrage de la console: %w", err), http.StatusInternalServerError)
			return
		}
		defer ptmx.Close()

		select {
		case consoleSlots <- struct{}{}:
		default:
			killCommand(cmd)
			jsonError(w, i18n.Errorf("trop de consoles ouvertes (%d max)", consoleMaxSessions), http.StatusTooManyRequests)
			return
		}
		defer func() { <-consoleSlots }()

		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			// L'origine est validée ci-dessus avec sameOrigin ; le navigateur
			// Safari peut envoyer Origin: null sur un POST de formulaire, mais
			// le handshake WS d'une page same-origin envoie normalement l'origine.
			InsecureSkipVerify: true,
		})
		if err != nil {
			killCommand(cmd)
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(1 << 20)

		if err := consoleAudit.Record("open", name, remote, sessionHash(sess), nil); err != nil {
			killCommand(cmd)
			_ = conn.Close(websocket.StatusInternalError, "audit indisponible")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), consoleMaxDuration)
		defer cancel()
		err = bridgePTY(ctx, conn, ptmx, cmd)
		switch websocket.CloseStatus(err) {
		case websocket.StatusNormalClosure, websocket.StatusGoingAway:
			err = nil
		}
		_ = consoleAudit.Record("close", name, remote, sessionHash(sess), err)
	}
}

func killCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
}

type resizeMessage struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

func bridgePTY(ctx context.Context, conn *websocket.Conn, ptmx *os.File, cmd *exec.Cmd) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	done := make(chan error, 2)
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
				werr := conn.Write(wctx, websocket.MessageBinary, buf[:n])
				wcancel()
				if werr != nil {
					done <- werr
					return
				}
			}
			if err != nil {
				done <- nil
				return
			}
		}
	}()
	go func() {
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				done <- err
				return
			}
			if typ == websocket.MessageText {
				var msg resizeMessage
				if json.Unmarshal(data, &msg) == nil && msg.Type == "resize" && msg.Cols > 0 && msg.Rows > 0 {
					_ = pty.Setsize(ptmx, &pty.Winsize{Cols: msg.Cols, Rows: msg.Rows})
					continue
				}
				// Compatibilité : certains clients envoient les frappes en texte.
				// Tout texte qui n'est pas un message de contrôle va au PTY.
			}
			if _, err := ptmx.Write(data); err != nil {
				done <- err
				return
			}
		}
	}()

	err := <-done
	cancel()
	_ = ptmx.Close()
	killCommand(cmd)
	return err
}
