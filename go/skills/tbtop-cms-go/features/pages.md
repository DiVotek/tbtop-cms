<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Pages and page types

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Pages

The page tree with its editor; host code writes pages through the same rules.

- `CMS.Pages()`: Pages writes pages from host code with the pages API's rules
- `cms.pages` admin page: Pages (Content → Pages)
- `cms.pages.edit` admin page: Edit page

## Page types

Kinds of page with fields of their own, and what each does in the tree and the pages list.

- `Config.PageTypes`: PageTypes are every page type the site has, in order
- `DefaultPageTypes()`: DefaultPageTypes are the stock page, category and article types, a recipe the host lists in Config.PageTypes
- `PageType`: PageType is a kind of page

### Typed page fields

The type works out page.fields itself, typed for the frontend.

- `PageTypeResolver`: PageTypeResolver computes page.fields itself from the stored values, already in the page's locale

### Subtypes

A variant of a type (a service under article) with its own fields and the base's tree rules.

- `ChildSubtyped`: ChildSubtyped names the subtype a new article under a page of this type gets when none is picked (a "Services" category's children are services)
- `Subtype`: Subtype makes a page type a subtype of another registered type, its base (a "service" under "article")

### Starter blocks

A new page of the type starts with blocks instead of empty.

- `PageTemplate`: PageTemplate gives a page type its default blocks

### Place in the tree and the list

Which parents a type takes, and its tab on the pages list.

- `ListedInAll`: ListedInAll keeps a type's pages out of the pages list's All tab when it answers false (tags under a "Tags" category would crowd it)
- `Nesting`: Nesting is a page type's place in the tree
- `PluralLabeled`: PluralLabeled names a type's tab on the pages list ("Products"), through the host's dictionary as Labeled

## Page pickers

A field that picks pages: limited to some types, capped, or creating the missing page in place.

- `CMS.RebuildPageRefs()`: RebuildPageRefs recomputes the whole index from every page's type fields, trashed pages included; it returns the rows written
- `PagesCreatable()`: PagesCreatable adds "+ Create" to a pages field limited to one type (PagesOf first)
- `PagesMax()`: PagesMax lets a pages field hold at most n pages
- `PagesOf()`: PagesOf limits a pages field to pages of the given types, each "type" (any subtype) or "type/subtype"; calling it again adds pairs, and a field it never sees offers every page
- `cms:page-refs:rebuild`: Recompute the page references index (tbtop_page_refs) from every page's type fields

## Archive pages

Tag and topic pages stay out of the index while no page picks them.

- `ArchiveType`: ArchiveType names the pages field through which other pages pick pages of this type ("tags" for a tag type)

## Source-backed pages

One page per object the host keeps in its own tables (a product, a listing), written by a sync.

- `CMS.SourcePages()`: SourcePages is the host's way to create, publish and retire source-backed pages
- `SourceAdmin`: SourceAdmin links a source-backed page's editor to the admin screen of its object (the product's)
- `SourceBacked`: SourceBacked makes a page type's pages stand for objects the host owns elsewhere, one page per object, keyed by (type, source_id)
- `SourceSlugged`: SourceSlugged is a SourceBacked type whose pages take their slug in the default language from their object (a product's handle) through SourcePages.SetSlug

## System pages

Pages the site cannot work without (home, errors, search), found by key and not by slug.

- `CMS.InvalidSystemPages()`: InvalidSystemPages are the declared system pages sync would fail on, their type unregistered or needing a parent, as "home → page"
- `CMS.SyncSystemPages()`: SyncSystemPages creates each system page that has no row yet (a trashed row counts: restore it, don't duplicate it), published, in the default locale; it returns their keys
- `CMS.SystemPage()`: SystemPage is the row behind a system page key, published or not; nil before cms:system-pages created it
- `Config.SystemPages`: SystemPages are the host's system pages (cart, search), after the built-in home, error_4xx and error_5xx; one with a built-in key replaces it
- `SystemOnly`: SystemOnly says whether a type is only for its SystemPage (a cart), whose second page an editor makes would do nothing; such a type is kept out of the admin's type selects
- `cms:system-pages`: Create every declared system page that does not exist yet

## Breadcrumbs through another page

A page at the root for a short URL shows the trail of its category.

- `BreadcrumbParented`: BreadcrumbParented names the page a page's breadcrumbs go up through when that is not its parent in the tree

## Revisions

Snapshots of a page's content the editor can go back to.

**On by default**; the host's `Config.Revisions.Off` turns it off.

- `Config.Revisions.Keep`: Keep is how many snapshots a page keeps, the newest (25)
- `Config.Revisions.Off`: Off records no snapshots and hides the editor's Revisions panel; rows already stored stay

## Draft preview links

A signed link shows a page that is not live, without an admin session.

- `Config.Preview.LinkTTL`: LinkTTL is how long a signed preview link opens a page that is not live (72 hours)
