package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

func TestConsoleTicketStore(t *testing.T) {
	s := newConsoleTicketStore()
	tok, expires := s.Issue("session", "garage", "192.168.1.10")
	if tok == "" || expires.IsZero() {
		t.Fatal("ticket vide")
	}
	if err := s.Consume(tok, "session", "garage", "192.168.1.10"); err != nil {
		t.Fatal(err)
	}
	if err := s.Consume(tok, "session", "garage", "192.168.1.10"); err == nil {
		t.Fatal("ticket réutilisable")
	}

	tok, _ = s.Issue("session", "garage", "192.168.1.10")
	if err := s.Consume(tok, "autre", "garage", "192.168.1.10"); err == nil {
		t.Fatal("ticket accepté avec une autre session")
	}
	tok, _ = s.Issue("session", "garage", "192.168.1.10")
	if err := s.Consume(tok, "session", "autre", "192.168.1.10"); err == nil {
		t.Fatal("ticket accepté avec une autre jail")
	}
	tok, _ = s.Issue("session", "garage", "192.168.1.10")
	if err := s.Consume(tok, "session", "garage", "192.168.1.11"); err == nil {
		t.Fatal("ticket accepté avec une autre IP")
	}

	s.ttl = -time.Second
	tok, _ = s.Issue("session", "garage", "192.168.1.10")
	if err := s.Consume(tok, "session", "garage", "192.168.1.10"); err == nil {
		t.Fatal("ticket expiré accepté")
	}
}

func TestConsoleTemplateRenders(t *testing.T) {
	var buf bytes.Buffer
	data := struct {
		Name  string
		Error string
	}{Name: "garage"}
	if err := tpl.ExecuteTemplate(&buf, "bastille_console.html", data); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/static/xterm/xterm.js", "/console/ticket", "new Terminal", "garage"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("%q absent du template", want)
		}
	}
}

func TestBridgePTY(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		cmd := exec.Command("/bin/sh", "-c", "echo READY; cat")
		ptmx, err := pty.Start(cmd)
		if err != nil {
			return
		}
		defer ptmx.Close()
		_ = bridgePTY(ctx, conn, ptmx, cmd)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":80,"rows":24}`)); err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	// Compatibility: text frames that are not resize JSON go to the PTY.
	if err := conn.Write(ctx, websocket.MessageText, []byte("hello-text\n")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for !strings.Contains(out.String(), "READY") || !strings.Contains(out.String(), "hello") || !strings.Contains(out.String(), "hello-text") {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("lecture: %v (sortie=%q)", err, out.String())
		}
		if typ == websocket.MessageBinary {
			out.Write(data)
		}
	}
	_ = conn.Close(websocket.StatusNormalClosure, "done")
}
