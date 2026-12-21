//go:build ignore

// Copies React's types from the repo's node_modules, for the type check of
// site files: go generate ./cms/sitetypes, after bun install in the root.
package main

import (
	"log"
	"os"
)

func main() {
	for to, from := range map[string]string{
		"react/index.d.ts": "@types/react/index.d.ts", "react/global.d.ts": "@types/react/global.d.ts",
		"react/jsx-runtime.d.ts": "@types/react/jsx-runtime.d.ts", "csstype/index.d.ts": "csstype/index.d.ts",
		"react/LICENSE": "@types/react/LICENSE", "csstype/LICENSE": "csstype/LICENSE",
	} {
		raw, err := os.ReadFile("../../../node_modules/" + from)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(to, raw, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
