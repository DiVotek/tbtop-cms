<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Site setup

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## Installing

Migrations, languages and the first pages in one command.

- `Config.AdminPath`: AdminPath is the admin panel's path, for links in notifications ("/admin")
- `Config.BaseURL`: BaseURL is the site's absolute base URL without a trailing slash; "" takes the application's APP_URL
- `Config.Component`: Component is the Inertia component of a cms page ("Cms/Page")
- `Config.RootKind`: RootKind is the type of the render spec's root element ("Fragment")
- `cms:install`: Install the CMS
- `go doc`: `CMS.Install()`

## Languages

The site's languages, added and switched in the admin without a restart.

- `Config.Languages`: Languages are what cms:install seeds, in sort order
- `cms.languages` admin page: Languages
- `go doc`: `CMS.DefaultLocale()`, `CMS.DeleteLanguage()`, `CMS.ForceDeleteLanguage()`, `CMS.Languages()`, `CMS.RestoreLanguage()`, `CMS.SaveLanguage()`, `LocalesOf()`

## Name, logo and favicon

The site's name per language, its logo and the browser tab icon.

The favicon is a picture the editor uploads. The cms does not generate one, nor its other sizes.

- `cms.site-settings` admin page: Site (Settings → Site)
- `site.favicon` (Settings → Site): Favicon
- `site.logo` (Settings → Site): Logo
- `site.name` (Settings → Site): Site name

## The host's own settings

A settings page for values of the site itself, private or read by the frontend.

- `Config.SettingsGroups`: SettingsGroups are the host's own settings, a page each under Settings
- `go doc`: `CMS.SaveSettings()`, `CMS.Settings()`, `PublicSettings`, `Secret()`, `SettingsGroup`, `SettingsTabURL()`, `Tabbed`

## Translating texts

The host's and the cms's own strings in another language, or worded differently.

Word both in the host's `lang/{locale}.json`: its own texts by their English text, the cms's under
`tbtop-cms::`. `cmslang.Check(lang.Files)` in a test catches a typo in a key.

- `go doc`: `CMS.T()`

## URL helpers

Slugs as Laravel makes them per language, and a check that a link is safe to print.

- `go doc`: `SafeHref()`, `Slugify()`

## Admin dashboard and client

The first page of the admin, and the cms's part of its prebuilt frontend.

- `cms.dashboard` admin page: Dashboard
- `go doc`: `AdminPlugin()`
