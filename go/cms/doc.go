// Package cms is tbtop cms for Laravel for Go: pages built from blocks,
// rendered by json-render on the site and edited in a tbtop admin panel.
//
// A host lists its blocks, page types and layouts in a [Config], installs
// the package and lists it on its admin panel:
//
//	site := cms.New(cms.Config{
//		Blocks:      []cms.Block{blocks.Hero{}, Gallery{}},
//		PageTypes:   append(cms.DefaultPageTypes(), Landing{}),
//		SchemaTypes: cms.DefaultSchemaTypes(),
//		Layouts:     []cms.Layout{Promo{}},
//	})
//	panel := &admin.Panel{Prefix: "/admin", Packages: []admin.Package{site}}
//	Packages: []laravel.Package{site, admin.New(panel)}
//
// The package serves the site at a fallback route in the web group (so the
// host's Inertia middleware applies), robots.txt, the sitemap, llms.txt and
// the markdown twins, and adds its migrations and commands.
//
// Registration is explicit: every block, page type, layout, field type,
// settings group, collection and system page the site has is listed in
// [Config]. There is no init() registry and no code generation at build
// time. A wrong declaration (a duplicate key, a Resolve with the wrong
// signature, a page type naming an unknown schema type) fails the start, not
// a request.
//
// # Blocks
//
// A [Block] is Kind() plus Form(s): the admin form an editor fills. Its props
// on the site are the form's values resolved by field kind, unless the block
// has a typed Resolve(rc *ResolveContext, in Fields) (Props, error), which
// the cms finds by reflection when it starts. Optional interfaces add a
// label, category and description for the block picker ([Labeled],
// [Categorized], [Described]), schema.org data ([SchemaBlock]) and a
// markdown twin ([MarkdownBlock]). Package blocks holds two stock blocks,
// Hero and ContactForm, that double as examples.
//
// A form block embeds [Accepts] with the laravel-go request its form
// submits: the cms validates the submit into that request and hands it to
// the block's Handle, or stores it in the submissions inbox.
//
// # Resolving
//
// Resolve gets a [ResolveContext]: the page, the locale, the settings
// (rc.Setting), the host's strings (rc.T), the site request (rc.Query) and
// page lookups (rc.Children, rc.PagesOf, rc.ReferencedBy). The blocks of a
// page resolve concurrently. Records are read through a [Source] made with
// [NewSource]: rc.Load batches the keys every block asks for into one query
// per source.
//
// # Field types
//
// A [FieldType] is a stored value with its own admin field and its own
// resolve: link, pages, richtext, media and collection are built in, a host
// adds more in Config.FieldTypes. [Field] builds one typed for a form.
//
// # Page types, layouts and system pages
//
// A [PageType] is a kind of page with its own fields (page, category and
// article from [DefaultPageTypes]); optional interfaces place it in the tree
// ([Nesting]), give it schema.org types ([SchemaTyped]) or back it with a
// host object ([SourceBacked], written through [CMS.SourcePages]). A
// [Layout] wraps a page; the one keyed "shell" wraps every page. A
// [SystemPage] is a page the site must always have (home, error pages, a
// cart).
//
// # Settings, collections and languages
//
// A [SettingsGroup] is a page of the host's own settings under Settings;
// [Secret] reads its encrypted fields. A [Collection] is a kind of entry the
// editors manage (reviews, team members) that a collection field shows on a
// page. Content languages live in the languages table; host strings live in
// the application's lang/{locale}.json.
//
// # Notifications, API and commands
//
// Form submissions notify staff over mail, telegram and the admin bell;
// a host adds [NotificationType]s and channels, or replaces a built-in
// notification. Config.API turns on the token pages API under /api/cms/v1.
// The package registers its commands under cms: (cms:install, cms:doctor,
// cms:blocks:types, cms:admin:create …).
//
// # Frontend types
//
// cms:blocks:types writes zod schemas and TypeScript types for every block's
// props, page type, layout, collection entry and the cms prop from their Go
// definitions, so a renamed Go field breaks the frontend build rather than
// a page. Run it with --check in CI.
//
// # Reading the docs
//
// Every exported name carries its doc comment; read them for the installed
// version with go doc, for example:
//
//	go doc github.com/DiVotek/tbtop-cms/go/cms Block
//	go doc github.com/DiVotek/tbtop-cms/go/cms ResolveContext
//
// The module directory (go list -m -f '{{.Dir}}' github.com/DiVotek/tbtop-cms/go)
// holds the source, the runnable examples (cms/example_test.go) and
// README.md, the long-form host guide. The admin's skills:install command
// writes the cms agent skill ([CMS.Skills]) into the app's .agents/skills.
package cms
