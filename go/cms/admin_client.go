package cms

import (
	"embed"
	"io/fs"
	"sync"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

//go:embed all:client/bundle
var adminBundle embed.FS

var adminClient = sync.OnceValue(func() *admin.Client {
	files, err := fs.Sub(adminBundle, "client/bundle")
	if err != nil {
		panic(err)
	}

	return &admin.Client{Namespace: "tbtop-cms", Files: files, Entry: "client.tsx"}
})

// AdminClient is the cms admin client, embedded in this module: the tbtop
// admin client with the cms field clients and blocks, built by
// go/bin/build-admin-client from resources/js/cms/admin/client.tsx. The cms
// sets it as the panel's Client unless the host set one: a host with field
// clients or blocks of its own builds its own entry (importing
// resources/js/cms/admin/blocks) and sets that, or admin.HostClient() for its
// Vite build.
func AdminClient() *admin.Client { return adminClient() }
