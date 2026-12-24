<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Site setup

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Installing

Migrations, languages and the first pages in one command.

- `CMS.Install()`: Install adds each configured language whose locale is missing, then the missing system pages
- `Config.AdminPath`: AdminPath is the admin panel's path, for links in notifications ("/admin")
- `Config.BaseURL`: BaseURL is the site's absolute base URL without a trailing slash; "" takes the application's APP_URL
- `Config.Component`: Component is the Inertia component of a cms page ("Cms/Page")
- `Config.RootKind`: RootKind is the type of the render spec's root element ("Fragment")
- `cms:install`: Install the CMS

## Languages

The site's languages, added and switched in the admin without a restart.

- `CMS.DefaultLocale()`: DefaultLocale is the default language's locale
- `CMS.DeleteLanguage()`: DeleteLanguage moves a language to the trash; the default is refused
- `CMS.ForceDeleteLanguage()`: ForceDeleteLanguage removes a trashed language for good
- `CMS.Languages()`: Languages are the site's languages out of the trash, in their order; the default one has IsDefault
- `CMS.RestoreLanguage()`: RestoreLanguage brings a trashed language back
- `CMS.SaveLanguage()`: SaveLanguage creates (id 0) or edits a language in one transaction
- `Config.Languages`: Languages are what cms:install seeds, in sort order
- `LocalesOf()`: LocalesOf are the locales of the page or layout ctx resolves (ctx a ResolveContext or made from one); false elsewhere, as in a JSON route, where the caller picks the language itself
- `cms.languages` admin page: Languages

## Name, logo and favicon

The site's name per language, its logo and the browser tab icon.

The favicon is a picture the editor uploads. The cms does not generate one, nor its other sizes.

- `cms.site-settings` admin page: Site (Settings → Site)
- `site.favicon` (Settings → Site): Favicon
- `site.logo` (Settings → Site): Logo
- `site.name` (Settings → Site): Site name

## The host's own settings

A settings page for values of the site itself, private or read by the frontend.

- `CMS.SaveSettings()`: SaveSettings writes only the keys of values into the settings group (Site, SEO, a host's own group), with the group's rules, as PATCH /settings/{group}; it answers the group's values
- `CMS.Settings()`: Settings are every stored setting by key ("site.name", "shop.currency"), JSON-decoded
- `Config.SettingsGroups`: SettingsGroups are the host's own settings, a page each under Settings
- `PublicSettings`: PublicSettings is a SettingsGroup the site reads
- `Secret()`: Secret is a Secret() setting decrypted with the app key
- `SettingsGroup`: SettingsGroup is a host's own site settings, with an admin page under Settings
- `SettingsTabURL()`: SettingsTabURL is the link to group's tab on its SettingsPage, under the panel prefix (/admin)
- `Tabbed`: Tabbed is a SettingsGroup shown as a tab of a page shared with the other groups of the same SettingsPage (a shop's selling, numbering, reviews…), in place of a menu item of its own

## Translating texts

The host's and the cms's own strings in another language, or worded differently.

Word both in the host's `lang/{locale}.json`: its own texts by their English text, the cms's under
`tbtop-cms::`. `cmslang.Check(lang.Files)` in a test catches a typo in a key.

- `CMS.T()`: T is the host string key in locale through the application's lang files (a language without it reads APP_FALLBACK_LOCALE's), else key itself, with :name placeholders filled from pairs

## URL helpers

Slugs as Laravel makes them per language, and a check that a link is safe to print.

- `SafeHref()`: SafeHref reports whether href is safe to put in a link
- `Slugify()`: Slugify is Laravel's Str::slug(text, '-', language)

## Admin dashboard and client

The first page of the admin, and the cms's part of its prebuilt frontend.

- `AdminPlugin()`: AdminPlugin is the cms admin plugin, embedded in this module
- `cms.dashboard` admin page: Dashboard
