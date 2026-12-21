// Package uisdk holds @ui-sdk/react (Apache-2.0, https://ui-sdk.dev) as site
// files import it: an ES module per entry for the browser, one script for the
// server render, its types for the type check and its docs for an agent.
// gen.go packs uisdk.zip.
package uisdk

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"maps"
	"slices"
	"sync"
)

//go:generate go run gen.go

//go:embed uisdk.zip
var packed []byte

// entry is what an entry loads, its own file first, and its exports.
type entry struct {
	Files   []string `json:"files"`
	Exports []string `json:"exports"`
}

type pack struct {
	files    *zip.Reader
	hash     string
	Version  string           `json:"version"`
	Modules  map[string]entry `json:"modules"`
	ssr      string
	ssrOnce  sync.Once
	contents sync.Map
}

var open = sync.OnceValue(func() *pack {
	r, err := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if err != nil {
		panic("uisdk.zip: " + err.Error())
	}
	sum := sha256.Sum256(packed)
	p := &pack{files: r, hash: hex.EncodeToString(sum[:6])}
	raw, err := fs.ReadFile(r, "manifest.json")
	if err == nil {
		err = json.Unmarshal(raw, p)
	}
	if err != nil {
		panic("uisdk.zip: " + err.Error())
	}

	return p
})

// Version is the packed @ui-sdk/react.
func Version() string { return open().Version }

// Hash names the pack's bytes, for URLs that never change.
func Hash() string { return open().hash }

// Names are the entries: accordion for @ui-sdk/react/accordion.
func Names() []string { return slices.Sorted(maps.Keys(open().Modules)) }

// Has reports whether @ui-sdk/react/{name} exists.
func Has(name string) bool { _, ok := open().Modules[name]; return ok }

// Needs are the browser files entry name loads, its own first.
func Needs(name string) []string { return open().Modules[name].Files }

// Exports are the values entry name exports; its types are in Types.
func Exports(name string) []string { return open().Modules[name].Exports }

// Browser is a browser file by name (dialog.js, c-….js).
func Browser(file string) ([]byte, bool) {
	p := open()
	if got, ok := p.contents.Load(file); ok {
		return got.([]byte), true
	}
	raw, err := fs.ReadFile(p.files, "browser/"+file)
	if err != nil {
		return nil, false
	}
	p.contents.Store(file, raw)

	return raw, true
}

// SSR is the script that puts every entry in globalThis.__tbtopSite.uiSDK.
func SSR() string {
	p := open()
	p.ssrOnce.Do(func() {
		raw, _ := fs.ReadFile(p.files, "ssr.js")
		p.ssr = string(raw)
	})

	return p.ssr
}

// LayerCSS is the library's own stylesheet, in the cascade layer
// theme.ui-sdk.
func LayerCSS() string {
	raw, _ := fs.ReadFile(open().files, "layer.css")

	return string(raw)
}

// Types are the packages' declarations, react/ and core/, with package.json.
func Types() fs.FS {
	sub, _ := fs.Sub(open().files, "types")

	return sub
}

// Doc is a page of the docs (components/dialog, styling-and-animation).
func Doc(name string) (string, bool) {
	raw, err := fs.ReadFile(open().files, "docs/"+name+".md")

	return string(raw), err == nil
}
