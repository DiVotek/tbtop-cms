---
name: tbtop-cms-content
description: Decides where each piece of a tbtop cms page's content goes (standard page field, type field, computed field, type template in React, block, Shell or layout). Use when modelling page types, designing blocks, importing or seeding a site, or when unsure whether something is a page, a block or a field.
---

# Where page content goes (tbtop cms for Go)

The cms has several places that could hold a piece of content. They are not interchangeable: each one decides who edits it, where it is stored and whether it survives a save. Walk this list for **every** piece of content a design shows. The first match wins.

## 1. The ladder

1. **Standard page fields.** Every page has them on its General tab, whatever its type, and they reach the site as `page.*`. They hold the page's own text and picture:
   - `name` is the short name. It is used in admin lists, breadcrumbs and as the label of links to the page.
   - `heading` is the H1.
   - `summary` is a short plain lead or teaser. It is also the meta description when SEO sets none.
   - `body` is the page's main rich text, its description. A block reads it as `rc.PageBodyHTML()`.
   - `image` is the main picture. It is also og:image and the sitemap image.
   - The browser title is the SEO tab's meta title, not a content field.
2. **Type fields.** Extra per-page data the standard fields cannot hold goes in the page type's `Fields(s)`. Put it on a subtype when only that kind of page has it. A type field never stands in for a standard one: the description stays `body` and the picture stays `image`. A second text placed somewhere else (a lead above a form, a note under a price) is a type field.
3. **Links to other pages.** Use a `cms.Pages` type field on one side. The other side reads the reverse list with `rc.ReferencedBy*` and stores nothing.
4. **Values computed from other pages or the tree.** Child tiles, a sidebar tree, a reverse list with more than `{id, name, url}`, a value read off the parent: compute them in the type's `ResolveFields`. They ship in `page.fields`; nothing is stored and no editor types them.
5. **Markup every page of the type has** (banner, profile card, sidebar, the frame around `body`). This is the type's template in host React, picked by `page.subtype` or `page.type` and drawn from `page.*` and `page.fields`. The page's blocks render in a slot inside it.
6. **Blocks.** Use them for optional sections an editor adds, removes or reorders per page. Every block is offered on every page, so a block must make sense anywhere. Something only one type has belongs in its frame (5) or its fields (2).
7. **The Shell and layouts.** Content that is the same on every page (header, footer, contacts) goes in Shell fields or a Shell blocks area. Chrome for a group of types goes in a `Layout` that the type names in `Layout()`. Content the same on a set of pages the editor picks is a shared block. Fixed labels a template prints ("Related services") are host translations, not content.
8. **`Template(page)`** only gives starter blocks: a new page starts with a copy, and a page whose content is null renders them. Once a page is saved, the copy is the page's own and the template no longer changes it. So a template is never the frame of a type. Put the frame in rule 5.

## 2. Blocks versus pages

- A **page** has a URL, a place in the tree, SEO and a type. Something a visitor opens on its own (a service, a doctor, an article) is a page of a type, never a block that lists hard-coded items.
- A **block** is a section of a page. It has no URL and no SEO.
- A **collection entry** (`cms.Collection`) has no URL of its own but is reused across pages, like reviews, team members or vacancies. Pick it in a block with `cms.CollectionPick`, read it in code with `rc.Collection`.
- A **source-backed page** belongs to an object the host owns in its own tables, like a product. Host code writes it through `site.SourcePages()`; the admin never creates one.
- One block kind, one job. Make a new kind when the shape differs. Do not add a `variant` select that switches between unrelated layouts.

## 3. Choosing a field

- A list of single short texts (advantages, topics, labels) is `s.Tags(name)`, not a repeater with one text field. Use a repeater only when an item has two or more fields, a non-text field (media, link, select), or the editor must reorder items.
- A link an author picks (page, URL, email, phone) is `cms.Field[cms.Link](s, name)`. Store the link value, never a resolved href; it is resolved when the page renders.
- Translatable fields store `{locale: value}`. Read them already flattened to the request locale in `Resolve` or `ResolveFields`.

## 4. Mistakes seen in real imports

- **Every fixed part became a block.** The banner, description, computed lists, child tiles and profile card were each made into blocks, and editors attached them to every page by hand. The fix is rules 1, 4 and 5.
- **The description went into a type field** (`intro`). `body` stayed empty on almost every page, and pixel checks still passed. The fix is rule 1.
- **The template was used as the frame.** The fixed parts disappeared from, or froze on, each page once it was saved. The fix is rule 5.

## 5. After modelling or importing: count the fills

Render checks do not show where text is stored. Count per type how many pages fill `heading`, `summary`, `body`, `image` and each type field, in the default locale. Read the counts against the ladder:

- `body` is empty on most pages of a type while a type field is full: the description went into a type field.
- A type field holds the same value on every page: it is copy for the template or the Shell, not per-page data.

Done when every type's counts match the ladder.
