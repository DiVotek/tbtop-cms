<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Blocks and fields

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Blocks

The pieces an editor builds a page from, each a Go type with its React component.

- `Block`: Block is a block kind
- `Blocks()`: Blocks is a block list field for a layout
- `Categorized`: Categorized groups a block in the picker by its key; content, forms, media, shop, navigation and layout are titled in the cms's own words, any other through the application's lang files
- `Config.Blocks`: Blocks are the block kinds pages and layouts may hold
- `Described`: Described adds a line under a block's name in the picker
- `Labeled`: Labeled names a block (a page type, a field type) in the admin

## Generated site types

The frontend build breaks when a block, layout or collection changes shape, not the page.

- `CMS.BlockTypes()`: BlockTypes are the generated files for path (the blocks types file; the registry goes next to it when a ./blocks folder sits there), with warnings about props typed unknown and blocks left out of the registry
- `CMS.BlockTypesFor()`: BlockTypesFor is BlockTypes with the components folder given
- `ZodModule()`: ZodModule is a TypeScript module of zod schemas, one per value, with the converter cms:blocks:types types block props with
- `ZodSchemer`: ZodSchemer is a type that writes its own JSON (MarshalJSON) saying what it writes, as a zod schema
- `cms:blocks:types`: Generate zod schemas and TS types for the registered blocks' props (and the component registry)

## Batched reads

A page reads each table once, however many blocks ask for its records.

- `NewSource()`: NewSource is a source over fetch

## Custom field types

A stored value with its own admin field and resolve (a product picker), reused across blocks.

- `Config.FieldTypes`: FieldTypes are added to the built-in link, pages, richtext, media and collection
- `Field()`: Field is a field of type T named name, ready for a block's Form, typed as T builds it, so the admin's setters chain on
- `FieldEditor`: FieldEditor adjusts a field type's field for the page editor (option search, locales); the field is used as is otherwise
- `FieldType`: FieldType is a cms field kind with its own stored form and resolve

## Shared blocks

One block placed on many pages and edited in one place.

- `cms.shared-blocks` admin page: Shared blocks (Content → Shared blocks)
- `cms.shared-blocks.edit` admin page: Edit shared block

## Layouts

What wraps a page (header, footer, banner areas), edited once for every page that uses it.

- `CMS.Layouts()`: Layouts writes layouts (Design → Layouts) from host code with the layouts API's rules
- `Config.Layouts`: Layouts are what wraps a page
- `InLayout`: InLayout names the layout (a Layout key) a page type renders in
- `Layout`: Layout is what wraps a page, filled once for every page that uses it
- `LayoutCaching`: LayoutCaching opts a layout out of the cache with Cache() false
- `cms.layouts` admin page: Layouts (Content → Layouts)
- `cms.layouts.area` admin page: Edit layout area
- `cms.layouts.edit` admin page: Edit layout

## Collections

Entries that are not pages (reviews, team members), with the built-in phones, emails and socials.

- `CMS.Entries()`: Entries reads and writes a collection's entries from host code with the collections API's rules
- `Collection`: Collection is a kind of entry, registered in Config.Collections
- `CollectionPick()`: CollectionPick is a field listing entries of the collection key
- `Config.Collections`: Collections are kinds of entries (reviews, team members), after the built-in phones, emails and socials
- `RelatedFielded`: RelatedFielded names the pages field the "related to this page" mode filters on (the first pages field by default; "" for none)
- `SingularLabeled`: SingularLabeled names one entry, for the create button (the label by default)
- `TitleFielded`: TitleFielded names the field shown as the entry's name in the admin list and the pickers (the first field by default)
- `cms.collections` admin page: Collections (Content → Directories)
- `cms.collections.edit` admin page: Edit entry

## Media library

Files and pictures with sizes and alt texts, on a local or remote disk.

- `CMS.FileURL()`: FileURL is the URL of a file on disk; false for a disk the site has no base for
- `CMS.MediaFiles()`: MediaFiles are the library files of ids, in one query; an id that is not in the library (or has no URL) is left out
- `CMS.MediaImage()`: MediaImage is one library item as an <img>; false when id is not in the library
- `CMS.MediaImages()`: MediaImages are the library items of ids as an <img>, as rc.MediaImage gives them inside a page (src, the srcset of its smaller copies, size, alt), for what renders a picture away from a page
- `Config.MediaDisks`: MediaDisks map a media disk to its URL base
- `media-library` admin page: Media library (Content → Media library)
