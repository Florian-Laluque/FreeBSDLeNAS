package mcpnas

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func fakeNAS(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "nas_session", Value: "ok", Path: "/"})
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	mux.HandleFunc("/api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("nas_session"); err != nil || c.Value != "ok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"session absente"}`)
			return
		}
		_, _ = io.WriteString(w, `{"hostname":"nas-test","config_present":true}`)
	})
	return httptest.NewServer(mux)
}

func connectMCP(t *testing.T, srvURL string, readOnly bool) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	client, err := NewClient(srvURL, "motdepasse", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Login(ctx); err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "nas-mcp-test", Version: "0"}, nil)
	Register(server, client, readOnly)
	ct, st := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := mcpClient.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) map[string]bool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool, len(res.Tools))
	for _, tool := range res.Tools {
		names[tool.Name] = true
	}
	return names
}

func TestReadOnlyTools(t *testing.T) {
	srv := fakeNAS(t)
	defer srv.Close()
	cs := connectMCP(t, srv.URL, true)
	names := toolNames(t, cs)
	if !names["nas_status"] || !names["nas_config"] {
		t.Fatalf("outils de lecture manquants: %v", names)
	}
	if names["nas_storage_execute"] || names["nas_dataset_create"] {
		t.Fatalf("outil mutant exposé en read-only: %v", names)
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "nas_status", Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("nas_status en erreur: %#v", res.Content)
	}
	if len(res.Content) == 0 {
		t.Fatal("contenu vide")
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, "nas-test") {
		t.Fatalf("contenu inattendu: %#v", res.Content)
	}
}

func TestWriteToolsAndDestructiveGuard(t *testing.T) {
	srv := fakeNAS(t)
	defer srv.Close()
	cs := connectMCP(t, srv.URL, false)
	names := toolNames(t, cs)
	for _, want := range []string{"nas_dataset_create", "nas_account_create", "nas_storage_preview", "nas_storage_execute"} {
		if !names[want] {
			t.Fatalf("%s absent en mode écriture: %v", want, names)
		}
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "nas_storage_execute",
		Arguments: map[string]any{
			"token": "jeton", "confirmation": "tank/data", "confirm": false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("nas_storage_execute avec confirm=false aurait dû échouer")
	}
}
