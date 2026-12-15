// nas-mcp expose l'API d'administration FreeBSDLeNAS comme serveur MCP.
// Transport stdio : l'agent lance ce binaire et parle JSON-RPC sur stdin/stdout.
// Les logs vont sur stderr pour ne pas polluer le protocole.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/mcpnas"
)

func envBool(name string) bool {
	v := os.Getenv(name)
	if v == "" {
		return false
	}
	b, _ := strconv.ParseBool(v)
	return b
}

func main() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	var (
		url      string
		password string
		insecure bool
		readOnly bool
		timeout  time.Duration
		selftest bool
		version  bool
	)
	flag.StringVar(&url, "url", envOr("NAS_URL", "https://127.0.0.1:8181"), "URL de l'UI/API du NAS")
	flag.StringVar(&password, "password", os.Getenv("NAS_PASSWORD"), "mot de passe admin (ou NAS_PASSWORD)")
	flag.BoolVar(&insecure, "insecure", envBool("NAS_INSECURE"), "accepter le certificat TLS auto-signé")
	flag.BoolVar(&readOnly, "read-only", envBool("NAS_READ_ONLY"), "n'exposer que les outils de lecture")
	flag.DurationVar(&timeout, "timeout", 90*time.Second, "timeout des requêtes HTTP")
	flag.BoolVar(&selftest, "selftest", false, "se connecter et afficher /api/v1/status puis quitter")
	flag.BoolVar(&version, "version", false, "afficher la version")
	flag.Parse()

	if version {
		fmt.Println("nas-mcp 0.1.0")
		return
	}
	if password == "" {
		log.Fatal("nas-mcp: mot de passe admin absent (--password ou NAS_PASSWORD)")
	}

	client, err := mcpnas.NewClient(url, password, insecure)
	if err != nil {
		log.Fatal(err)
	}
	client.SetTimeout(timeout)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Login(ctx); err != nil {
		log.Fatalf("nas-mcp: connexion: %v", err)
	}
	if selftest {
		out, err := client.Get(ctx, "/status")
		if err != nil {
			log.Fatal(err)
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "nas-mcp",
		Title:   "FreeBSDLeNAS",
		Version: "0.1.0",
	}, &mcp.ServerOptions{
		Instructions: "Administration de l'appliance FreeBSDLeNAS via /api/v1. " +
			"Les actions destructives passent par nas_storage_preview puis nas_storage_execute " +
			"avec confirmation humaine. En mode read-only, seuls les outils de lecture sont exposés.",
	})
	mcpnas.Register(server, client, readOnly)

	log.Printf("nas-mcp: connecté à %s (read-only=%v)", url, readOnly)
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		// EOF / fermeture du client = fin normale.
		if errors.Is(err, io.EOF) || strings.Contains(strings.ToLower(err.Error()), "server is closing") {
			return
		}
		log.Fatalf("nas-mcp: %v", err)
	}
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
