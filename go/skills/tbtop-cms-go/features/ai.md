<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# AI readers of the site

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## llms.txt

A map of the site for AI agents, at /llms.txt.

**Off by default**; `seo.llms_txt.enabled` turns it on.

- `Config.SEO.LlmsSections`: LlmsSections each add one "## title" file list to llms.txt after the page type sections
- `seo.llms_txt.enabled` (SEO → SEO settings → AI; default `false`): Publish llms.txt. Serves /llms.txt: a markdown map of the site for AI agents. Not served while indexing is off
- `seo.llms_txt.intro` (SEO → SEO settings → AI): Notes for AI
- `seo.llms_txt.per_type` (SEO → SEO settings → AI): Pages per type
- `seo.llms_txt.summary` (SEO → SEO settings → AI): Site summary for AI
- `seo.llms_txt.types` (SEO → SEO settings → AI): Page types to list. Leave all unticked to list every page type
- `go doc`: `LlmsSection`

## Pages as markdown

An agent reads a page's text at its URL plus .md, without running the site's JavaScript.

**Off by default**; `seo.markdown.enabled` turns it on.

- `seo.markdown.enabled` (SEO → SEO settings → AI; default `false`): Serve pages as markdown. Serves every live page as markdown at its URL plus .md. Not served while indexing is off
- `go doc`: `ChildrenMarkdown()`, `MarkdownBlock`, `PageTypeMarkdown`

## Content signals

Tell AI crawlers whether they may index the site, answer from it and train on it.

**Off by default**; `seo.content_signals.enabled` turns it on.

- `seo.content_signals.ai_input` (SEO → SEO settings → AI; default `true`): Allow use as AI input (answers, grounding)
- `seo.content_signals.ai_train` (SEO → SEO settings → AI; default `false`): Allow AI training
- `seo.content_signals.enabled` (SEO → SEO settings → AI; default `false`): Add Content-Signal to robots.txt. States in robots.txt how the content may be used (contentsignals.org). A signal, not an access control: crawlers decide whether to honour it
- `seo.content_signals.search` (SEO → SEO settings → AI; default `true`): Allow search indexing
