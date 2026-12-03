# Settings groups

A host's own site settings (shop currency, API keys, a banner text) are a
`SettingsGroup` class: one form, its own page under **Settings** in the admin,
typed reads in PHP and, if public, a resolved object on the site.

```php
use Tbtop\Admin\Dsl\S;
use Tbtop\Cms\Settings\Groups\SettingsGroup;

final class ShopSettings extends SettingsGroup
{
    public function key(): string { return 'shop'; }      // stored as shop.{field}; never rename
    public function label(): string { return __('Shop'); }
    public function isPublic(): bool { return true; }     // cms.settings.shop on the site

    public function fields(S $s): array
    {
        return [
            $s->tabs([
                ['label' => 'Main', 'children' => [
                    $s->text('currency')->default('UAH'),
                    $s->text('tagline')->translatable(),
                    $s->media('banner'),
                ]],
                ['label' => 'API', 'children' => [
                    $s->password('api_key')->secret()->clearable(),
                ]],
            ]),
        ];
    }

    public function currency(): string { return (string) $this->value('currency'); }
}
// config/tbtop-cms.php: 'settings' => ['groups' => [ShopSettings::class]]
```

| Member | Default | What it does |
|---|---|---|
| `key()` | — | Store prefix (`shop.currency`) and admin URL (`/admin/settings/shop`). `[a-z][a-z0-9_]*`; `site`, `seo`, `mail`, `notifications` are taken by the built-in pages |
| `label()`, `description()` | — / `null` | Menu entry and page title; subtitle |
| `fields(S $s)` | — | The `tbtop/admin` DSL, as `Block::form()`. Tabs, grids and sections are looked through; a repeater is one field. Field names have no dots |
| `isPublic()` | `false` | Whether `resolve()`'s output reaches the site as `cms.settings.{key}` |
| `order()` | `100` | Position in the Settings menu (built-in pages use 20–40) |
| `resolve(array $input, ResolveContext $ctx)` | every field by its kind (`FormResolver`) | What the site gets. `$input` is the stored values flattened to the locale, secrets left out. Override as in `Block::resolve()` |
| `beforeSave(array $input): array` | returns `$input` | Normalize the submitted values or throw `ValidationException`. A field left out of the result keeps its stored value |
| `saved(array $input): void` | nothing | Side effects after the values are stored |
| `value(string $field)` | — | Stored value, else the field's `->default()`. Raw: a locale map for a translatable field, a media id for media; secrets decrypted |
| `values()` | — | Every `value()` except secrets |

Resolve the group from the container to read it: `app(ShopSettings::class)->currency()`.
`app(SettingsGroups::class)->resolve($group, $locale)` gives the resolved shape
in PHP.

Rules the form already carries:

- `->default()` is shown in the admin and returned by `value()` until an
  editor saves the group. It is not written to the store.
- `$s->password()->secret()` is encrypted at rest (`Settings::isSecret()` is
  true for it), never shipped to the admin page, never passed to `resolve()`.
  Left empty on save it keeps the stored value; `->clearable()` adds Clear.
- Every save bumps the content cache version, so `cms.settings.{key}` is
  fresh on the next request.

The built-in Site, SEO and Notification settings pages are not groups: they
keep their flat keys (`cms.settings['site.name']`). Group keys cannot clash
with them: a group's object sits under its undotted key.
