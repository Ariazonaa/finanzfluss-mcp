// Command finanzfluss-mcp ist ein inoffizieller, nur lesender MCP-Server für den Finanzfluss Copilot.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/session"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/tools"
)

// version wird beim Release per -ldflags "-X main.version=..." gesetzt.
var version = "dev"

const baseURL = "https://hippoverse.finanzfluss.de/api/"

const usage = `Verwendung: finanzfluss-mcp [Befehl]

Befehle:
  serve     MCP-Server über stdio starten (Standard)
  login     Zugangsdaten abfragen und im Schlüsselbund speichern
  logout    Zugangsdaten aus dem Schlüsselbund entfernen
  version   Version anzeigen
  help      diese Hilfe anzeigen
`

func userAgent() string {
	return fmt.Sprintf("finanzfluss-mcp/%s (+https://github.com/Ariazonaa/finanzfluss-mcp)", version)
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "serve":
		return cmdServe()
	case "login":
		return cmdLogin()
	case "logout":
		return cmdLogout()
	case "version":
		fmt.Printf("finanzfluss-mcp %s\n", version)
		return 0
	case "help", "-h", "--help":
		fmt.Print(usage)
		return 0
	}
	fmt.Fprint(os.Stderr, usage)
	return 2
}

func cmdServe() int {
	log.SetOutput(os.Stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := api.New(baseURL, userAgent())
	mgr := session.New(client, creds.FromEnvOrKeyring(), time.Now)
	server := mcp.NewServer(&mcp.Implementation{Name: "finanzfluss-mcp", Version: version}, nil)
	tools.Register(server, client, mgr, time.Now)

	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Printf("Server beendet: %v", err)
		return 1
	}
	return 0
}
