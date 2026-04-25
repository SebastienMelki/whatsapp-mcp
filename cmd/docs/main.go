// Docs is a CLI tool that generates Mintlify MDX reference documentation
// from the authoritative code sources.
//
// Commands:
//
//	mcp       Generate docs/mcp-reference.mdx from mcp-go tool descriptors
//	          + integration/testdata/mcp/ goldens (DOCS-03)
//	webhooks  Generate docs/webhooks-reference.mdx from webhook/events.go
//	          + webhook/payloads_*.go + integration/testdata/webhooks/ goldens
//	          (DOCS-04; implemented in plan 06-09)
//	all       Run every subcommand
//
// Examples:
//
//	go run ./cmd/docs mcp
//	go run ./cmd/docs all
package main

import (
	"errors"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}
	switch os.Args[1] {
	case "mcp":
		if err := generateMCPReference("docs/mcp-reference.mdx", "integration/testdata/mcp"); err != nil {
			fmt.Printf("Error generating MCP reference: %v\n", err)
			os.Exit(1)
		}
	case "webhooks":
		if err := generateWebhookReference("docs/webhooks-reference.mdx", "./webhook", "integration/testdata/webhooks"); err != nil {
			fmt.Printf("Error generating webhooks reference: %v\n", err)
			os.Exit(1)
		}
	case "all":
		if err := generateMCPReference("docs/mcp-reference.mdx", "integration/testdata/mcp"); err != nil {
			fmt.Printf("Error generating MCP reference: %v\n", err)
			os.Exit(1)
		}
		if err := generateWebhookReference("docs/webhooks-reference.mdx", "./webhook", "integration/testdata/webhooks"); err != nil {
			fmt.Printf("Error generating webhooks reference: %v\n", err)
			os.Exit(1)
		}
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`docs — generate Mintlify MDX reference docs

Commands:
  mcp       Generate docs/mcp-reference.mdx (DOCS-03)
  webhooks  Generate docs/webhooks-reference.mdx (DOCS-04)
  all       Run every subcommand

Examples:
  go run ./cmd/docs mcp
  go run ./cmd/docs all`)
}

// generateWebhookReference is a stub that plan 06-09 replaces with the real
// webhook-reference generator. Wave 4 plan 06-08 only ships the MCP reference;
// plan 06-09 implements DOCS-04 by overwriting this function in a new file
// (cmd/docs/webhooks.go) and removing the stub below.
//
// TODO(06-09): replace stub with real webhook-reference generator.
func generateWebhookReference(out, pkgPath, goldenDir string) error {
	return errors.New("generateWebhookReference not implemented; plan 06-09 adds it")
}
