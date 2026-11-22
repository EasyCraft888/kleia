// Command codegen writes a Go file of typed module clients from a JSON list
// of tools (name, description, inputSchema).
//
//	go run ./tools/codegen -in tools/codegen/testdata/standin.json -out pkg/sdk/modules/standin.go -package modules
package main

import (
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "codegen:", err)
		os.Exit(1)
	}
}
