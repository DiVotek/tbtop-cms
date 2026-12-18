# Task: build a blog page from live components

You are the site's agent. The developer gave you primitives, data functions and
actions; you write the UI. Write five components for the page in
`pages/page.json`: the layout `Layout` and the blocks `Hero`, `LatestPosts`,
`Faq`, `Newsletter`. Each component is one file in `pages/<framework>/`
(`Layout.svelte` or `Layout.jsx`, and so on). The page props each component
gets are in `pages/page.json`.

After every edit run, from this folder:

    /tmp/livefw check <framework> pages/<framework>/<File>

It compiles the file the way the cms does on publish and renders it on the
server with its props from page.json. You are done when all five pass.

Rules:
- Edit only files in your `pages/<framework>/` folder. Do not read the other
  framework's folder, `agent-log/` or the Go sources; `TASK.md` and this API are all you need.
- A component may import only the framework (Svelte: `svelte`; Preact:
  `preact`, `preact/hooks`) and `@site/ui`, `@site/data`, `@site/actions`.
- Components render on the server first (SSR), then hydrate in the browser:
  no `window` or `document` during render.
- Style with Tailwind utility classes (Tailwind v4 builds them from your files).
  Make it look like a clean, modern blog.

## What each component does

- **Layout** (`siteName`, `nav: {label, href}[]`, and its children): header with
  the site name linking to `/` and the nav links; on small screens the nav
  collapses behind a menu button that toggles it; `main` with the children;
  footer `© 2026 <siteName>`.
- **Hero** (`title`, `subtitle`, `cta: {label, href}`): big heading, subtitle,
  the cta as a `Button` link.
- **LatestPosts** (`title`; data `posts` = `latestPosts({ limit: 6 })`): a grid
  of post cards (title linking to `url`, `date`, `author`, `excerpt`). Shows the
  first 3; a "Show all" button shows all 6 and becomes "Show fewer".
- **Faq** (`title`, `items: {question, answer}[]`): an accordion, one item open
  at a time; each question is a button with `aria-expanded`.
- **Newsletter** (`title`, `text`): an email form that calls the `subscribe`
  action. While it runs the button is disabled and says "Subscribing…"; on
  success show the returned `message` instead of the form; on failure show
  `errors.email` under the input.

## API

### @site/ui (the developer's primitives)

Svelte:
- `Button` props: `href?: string` (renders a link), `variant?: "primary" | "secondary"`,
  `type?: "button" | "submit"`, `disabled?: boolean`, `onclick?: (e) => void`, children.
- `Container` props: `class?: string`, children. Centers content at max width with side padding.

Preact: the same, with `onClick` instead of `onclick`.

### @site/data (data functions; the cms runs them on the server)

```ts
interface Post { title: string; url: string; excerpt: string; date: string /* YYYY-MM-DD */; author: string }
function latestPosts(args?: { limit?: number }): DataRef<Post[]>
```

A component asks for data by exporting `data`; the cms resolves each entry
before rendering and passes the result as the prop of the same name:

```js
export const data = { posts: latestPosts({ limit: 6 }) };
```

In Svelte, `data` is exported from `<script module>`.

### @site/actions

```ts
function action(name: string, input: object): Promise<
  { ok: true; data: any } | { ok: false; errors: Record<string, string> }>
```

Action `subscribe`: input `{ email }`, success data `{ message }`, failure
`errors.email`.

### Framework versions

Svelte 5 in runes mode (`$props`, `$state`, `$derived`, snippets, `{@render children()}`);
Preact 10 with hooks.
