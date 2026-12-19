package bootstrap

import _ "embed"

// ssrBundle is the demo's server render, built by `bun run
// build:go-demo-ssr` from resources/js/ssr.tsx: the cms runs it in its JS
// engine when INERTIA_SSR is on (spike of live components).
//
//go:embed ssr/ssr.js
var ssrBundle []byte
