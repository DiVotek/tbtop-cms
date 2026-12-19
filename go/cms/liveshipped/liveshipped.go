// Package liveshipped holds the live components the cms ships (spike): an
// agent uses them as they are or forks one by saving a source under its
// name.
package liveshipped

import "embed"

// Sources are the shipped components, Name.tsx each.
//
//go:embed *.tsx
var Sources embed.FS
