package cms

import (
	"embed"
	"io/fs"
	"sync"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

//go:embed all:client/bundle
var adminBundle embed.FS

var adminPlugin = sync.OnceValue(func() *admin.Client {
	files, err := fs.Sub(adminBundle, "client/bundle")
	if err != nil {
		panic(err)
	}

	return &admin.Client{Namespace: "tbtop-cms", Files: files, Entry: "plugin.ts"}
})

// AdminPlugin is the cms admin plugin, embedded in this module: the cms field
// clients and blocks (resources/js/cms/admin), loaded on top of the panel's
// client and built by go/bin/build-admin-client. The cms adds it to
// Panel.ClientPlugins, so a cms host needs no client build for the admin. A
// panel on admin.HostClient() gets none: the host's entry imports
// resources/js/cms/admin/blocks itself, as before.
func AdminPlugin() *admin.Client { return adminPlugin() }
