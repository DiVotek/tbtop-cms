<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Blocks and fields

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## Blocks

The pieces an editor builds a page from, each a Go type with its React component.

- `Config.Blocks`: Blocks are the block kinds pages and layouts may hold
- `go doc`: `Block`, `Blocks()`, `Categorized`, `Described`, `Labeled`

## Generated site types

The frontend build breaks when a block, layout or collection changes shape, not the page.

- `cms:blocks:types`: Generate zod schemas and TS types for the registered blocks' props (and the component registry)
- `go doc`: `CMS.BlockTypes()`, `CMS.BlockTypesFor()`, `ZodModule()`, `ZodSchemer`

## Batched reads

A page reads each table once, however many blocks ask for its records.

- `go doc`: `NewSource()`

## Custom field types

A stored value with its own admin field and resolve (a product picker), reused across blocks.

- `Config.FieldTypes`: FieldTypes are added to the built-in link, pages, richtext, media and collection
- `go doc`: `Field()`, `FieldEditor`, `FieldType`

## Shared blocks

One block placed on many pages and edited in one place.

- `cms.shared-blocks` admin page: Shared blocks (Content → Shared blocks)
- `cms.shared-blocks.edit` admin page: Edit shared block

## Layouts

What wraps a page (header, footer, banner areas), edited once for every page that uses it.

- `Config.Layouts`: Layouts are what wraps a page
- `cms.layouts` admin page: Layouts (Content → Layouts)
- `cms.layouts.area` admin page: Edit layout area
- `cms.layouts.edit` admin page: Edit layout
- `go doc`: `CMS.Layouts()`, `InLayout`, `Layout`, `LayoutCaching`

## Collections

Entries that are not pages (reviews, team members), with the built-in phones, emails and socials.

- `Config.Collections`: Collections are kinds of entries (reviews, team members), after the built-in phones, emails and socials
- `cms.collections` admin page: Collections (Content → Directories)
- `cms.collections.edit` admin page: Edit entry
- `go doc`: `CMS.Entries()`, `Collection`, `CollectionPick()`, `RelatedFielded`, `SingularLabeled`, `TitleFielded`

## Media library

Files and pictures with sizes and alt texts, on a local or remote disk.

- `Config.MediaDisks`: MediaDisks map a media disk to its URL base
- `media-library` admin page: Media library (Content → Media library)
- `go doc`: `CMS.FileURL()`, `CMS.MediaFiles()`, `CMS.MediaImage()`, `CMS.MediaImages()`
