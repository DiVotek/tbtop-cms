<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Pages and page types

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## Pages

The page tree with its editor; host code writes pages through the same rules.

- `cms.pages` admin page: Pages (Content → Pages)
- `cms.pages.edit` admin page: Edit page
- `go doc`: `CMS.Pages()`

## Page types

Kinds of page with fields of their own, and what each does in the tree and the pages list.

- `Config.PageTypes`: PageTypes are every page type the site has, in order
- `go doc`: `DefaultPageTypes()`, `PageType`

### Typed page fields

The type works out page.fields itself, typed for the frontend.

- `go doc`: `PageTypeResolver`

### Subtypes

A variant of a type (a service under article) with its own fields and the base's tree rules.

- `go doc`: `ChildSubtyped`, `Subtype`

### Starter blocks

A new page of the type starts with blocks instead of empty.

- `go doc`: `PageTemplate`

### Place in the tree and the list

Which parents a type takes, and its tab on the pages list.

- `go doc`: `ListedInAll`, `Nesting`, `PluralLabeled`

## Page pickers

A field that picks pages: limited to some types, capped, or creating the missing page in place.

- `cms:page-refs:rebuild`: Recompute the page references index (tbtop_page_refs) from every page's type fields
- `go doc`: `CMS.RebuildPageRefs()`, `PagesCreatable()`, `PagesMax()`, `PagesOf()`

## Archive pages

Tag and topic pages stay out of the index while no page picks them.

- `go doc`: `ArchiveType`

## Source-backed pages

One page per object the host keeps in its own tables (a product, a listing), written by a sync.

- `go doc`: `CMS.SourcePages()`, `SourceAdmin`, `SourceBacked`, `SourceSlugged`

## System pages

Pages the site cannot work without (home, errors, search), found by key and not by slug.

- `Config.SystemPages`: SystemPages are the host's system pages (cart, search), after the built-in home, error_4xx and error_5xx; one with a built-in key replaces it
- `cms:system-pages`: Create every declared system page that does not exist yet
- `go doc`: `CMS.InvalidSystemPages()`, `CMS.SyncSystemPages()`, `CMS.SystemPage()`, `SystemOnly`

## Breadcrumbs through another page

A page at the root for a short URL shows the trail of its category.

- `go doc`: `BreadcrumbParented`

## Revisions

Snapshots of a page's content the editor can go back to.

**On by default**; the host's `Config.Revisions.Off` turns it off.

- `Config.Revisions.Keep`: Keep is how many snapshots a page keeps, the newest (25)
- `Config.Revisions.Off`: Off records no snapshots and hides the editor's Revisions panel; rows already stored stay

## Scheduled publishing

A page goes live and comes down at the times the editor set (Publish at, Unpublish at), with no job to write.

## Draft preview links

A signed link shows a page that is not live, without an admin session.

- `Config.Preview.LinkTTL`: LinkTTL is how long a signed preview link opens a page that is not live (72 hours)
