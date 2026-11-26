// Command finanzfluss-mcp ist ein inoffizieller, nur lesender MCP-Server für den Finanzfluss Copilot.
package main

import (
	"fmt"
	"os"
)

// version wird beim Release per -ldflags "-X main.version=..." gesetzt.
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == "version" {
		fmt.Printf("finanzfluss-mcp %s\n", version)
		return 0
	}
	fmt.Fprintln(os.Stderr, "Verwendung: finanzfluss-mcp [serve|login|logout|version]")
	return 2
}
