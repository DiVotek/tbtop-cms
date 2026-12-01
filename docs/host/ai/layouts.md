# Shell and layouts

What wraps a page, like a Blade layout. The **Shell** wraps every page
(header, footer, site-wide chrome). A **Layout** wraps the pages of the
types that name it, inside the Shell. Each has its own fields, filled once
in the admin (Design → Layouts) and shared by every page it wraps. There are
no slots: a block list is just a field of kind `blocks`.

Source: `src/Layout/Layout.php`, `Shell.php`, `Layouts.php`,
`LayoutResolver.php`, `LayoutValues.php`, `BuiltIn/DefaultShell.php`,
`src/Admin/Fields/Blocks.php`.

## Block, layout or Shell

| What | Where | Example |
|---|---|---|
| A section that makes sense on any page | a **block** | Hero, FAQ, popular products |
| What every page of a type has, its domain logic included | that type's **Layout** | the docs sidebar; the cart's items, total and recalculation |
| What every page has | the **Shell** | header and footer links, copyright |

A block never decides where it may go: every block is offered on every page
and in every `blocks` field. What only one type needs is not a block but
its Layout (fields, `resolve()`, the React component), so a page type with
nothing of its own, like home, names no Layout. A system page with logic
(the cart) names its Layout itself, without a page type of its own. Why:
`docs/adr/0002-page-type-logic-lives-in-its-layout.md`.

Data of the visitor (a cart, the signed-in user) is not cached: either the
Layout returns false from `cache()` and reads it in `resolve()`, or its
React component loads it from your own API.

## Declaring a layout

```php
use Tbtop\Admin\Dsl\S;
use Tbtop\Cms\Admin\Fields\Blocks;
use Tbtop\Cms\Layout\Layout;

final class DocsLayout extends Layout
{
    public function key(): string { return 'docs'; }          // addresses the stored values, and the React layout's key
    public function label(): string { return 'Documentation'; }

    public function fields(S $s): array
    {
        return [
            $s->text('title')->translatable()->default(['en' => 'Docs']),
            $s->media('logo'),
            Blocks::make('sidebar')->label('Sidebar'),        // a block list, edited in the block editor
        ];
    }
}
```

Name it by class from a page type or a system page:

```php
final class DocPageType extends BasePageType
{
    protected ?string $layout = DocsLayout::class;
}

final class Cart extends SystemPage
{
    protected ?string $layout = CartLayout::class;   // no page type of its own needed
}
```

Naming a layout registers it. `config('tbtop-cms.layout.layouts')` lists
only the ones nothing names yet (to fill them in the admin first).
`BasePageType::layout()` and `SystemPage::layout()` return the property; a
type that implements `PageTypeInterface` directly implements `layout()`.

Which one a page gets: its system page's, else its subtype's, else its base
type's; null on all means the Shell alone. The choice is not stored, so it
may change at any time, unlike a system page's `type()`. A class that is
not a `Layout`, or is a `Shell`, throws `InvalidArgumentException` when the
layouts boot. A layout belongs to no type: any number may name it, and its
values are filled once for all of them.

The form is the `Block::form()` DSL: `->default()`, `->translatable()`,
media, links, repeaters, tabs and grids. Override `resolve($input, $ctx)` to
shape what the site gets (default: every field by its kind, as a block) and
`beforeSave($input)` to normalize or reject (`ValidationException`) the
submitted values. A field the form leaves out is kept as stored; values of a
field no longer declared are dropped on the next save.

## The Shell

`config('tbtop-cms.layout.shell')`, default `DefaultShell`: fixed fields,
no blocks. `header_links` and `footer_links` are repeaters of one `link`
(each resolves to `{link: {href, type, label}}`), `copyright` is
translatable text. The logo and contacts are site settings, not Shell
fields. Replace or extend it:

```php
final class SiteShell extends DefaultShell   // or extends Shell for a blank one
{
    public function fields(S $s): array
    {
        return [...parent::fields($s), $s->text('phone'), Blocks::make('banner')];
    }
}
```

Its key is always `shell` (final in `Shell`).

## `blocks` fields

`Blocks::make('name')` (also `$s->blocks('name')` at runtime; PHPStan only
knows the static form). Each one is stored as its own block area, a
`tbtop_layouts` row with `slot = '{layout}.{field}'` and the envelope in
`content` — the shape of `Page::$content`. Everything that worked on the old
header/footer slots works on every area: shared blocks, problem blocks,
form blocks (`FormBlockLocator` searches all areas), the `cms:doctor` row
checks. The picker offers every registered block.

Only Layout and Shell forms support `blocks`: elsewhere nothing stores it
and the admin client draws it as an unknown field.

The layout's own field values are stored in `data` on the row whose `slot`
is the layout key (`docs`, `shell`).

## What the site gets

| Prop | Shape | Notes |
|---|---|---|
| `cms.shell` | `{key: 'shell', data}` | shared on every response |
| `page.layout` | `{key, data} \| null` | the page type's Layout |
| `cms.layout` | `{[field]: list<ResolvedBlock>}` | the Shell's blocks fields as block lists — the pre-layouts prop, kept for existing hosts; empty on `DefaultShell` |

`data` is `resolve()`'s output. Each blocks field in it is a render spec
`{root, elements}` like the page's `render`, so it goes straight into
`<CmsBlocks spec={data.sidebar} />`. Both are cached per layout and locale
(`layout:{key}:{locale}`, `rememberLive`) and invalidated by `LayoutSaved`.
A layout whose `resolve()` reads the visitor (a cart, the signed-in user)
returns false from `cache()`: it resolves on every request instead. Loading
such data in the React layout component from your own API works too.
Form blocks get `action` per request, bound to the current page or the home
page.

## React

`@cms/CmsLayout` turns a page component into one with an Inertia persistent
layout: Shell around Layout around page. A layout component keeps its state
across visits while the page keeps the same Layout key.

```tsx
// resources/js/pages/Cms/Page.tsx
import { CmsPageContent } from "@cms/CmsPage";
import { CmsBlocks, withCmsLayouts, type LayoutComponent } from "@cms/CmsLayout";

const Shell: LayoutComponent = ({ data, children }) => (
    <>
        <CmsBlocks spec={data.header} />
        <main>{children}</main>
        <CmsBlocks spec={data.footer} />
    </>
);

const Docs: LayoutComponent = ({ data, children }) => (
    <div className="docs">
        <aside><CmsBlocks spec={data.sidebar} /></aside>
        <article>{children}</article>
    </div>
);

export default withCmsLayouts(CmsPageContent, { shell: Shell, layouts: { docs: Docs } });
```

`CmsPageContent` and `<CmsBlocks>` draw with the package's own catalog and
registry; a host with its generated ones passes them (`useCmsRender()` reads
them in a host component):
`withCmsLayouts(CmsPageContent, { shell, layouts, catalog, registry })`.

The stock `@cms/CmsPage` default export is
`withCmsLayouts(CmsPageContent, { shell: DefaultShell })`: the header links
above the page, the footer links and copyright below. A Layout key with no component renders the Shell alone.

`data` is typed `Record<string, unknown>`: the generator does not emit
layout types yet, so cast it in the component.

## Upgrading from slots

Migration `2026_12_01_000001` adds `data` and renames the `header`/`footer`
rows to `shell.header`/`shell.footer`: content is kept. A host
that seeded `['slot' => 'header']` by string seeds `'shell.header'`.

`DefaultShell` has fixed fields instead of the `header`/`footer` blocks
fields, so those rows are no longer rendered or listed. They are not
deleted (`cms:doctor` warns about them as `orphaned_shell_blocks`): declare
the fields on your Shell and the content comes back as it
was:

```php
final class SiteShell extends DefaultShell
{
    public function fields(S $s): array
    {
        return [...parent::fields($s), Blocks::make('header'), Blocks::make('footer')];
    }
}
```

`Tbtop\Cms\Layout\Slots` is gone: write the address (`'shell.header'`) or
`$layout->area('header')`. `cms.layout` lists the Shell's blocks fields, so
it is empty on `DefaultShell`.
