// Package sitetypes holds React's type declarations (@types/react, csstype),
// which the type check of site files reads; gen.go copies them.
package sitetypes

import "embed"

//go:generate go run gen.go

// Files are react/ and csstype/.
//
//go:embed react/*.d.ts csstype/*.d.ts
var Files embed.FS
