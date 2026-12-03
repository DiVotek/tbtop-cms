# Backlog

- `Blocks::make('sidebar')->only([NavLinks::class])` — let a `blocks` field limit which kinds its picker offers. The limit belongs to the container, not the block (`placements()` was dropped for that reason). Not built until a real layout needs it.
- Autodiscover system pages (and their published replacements) from `app/SystemPages`, like `blocks.discover`, so `pages.system` needs no list. A discovered class extending a built-in replaces it as a listed one does today.
- One way to customise a package default: system pages take a published subclass listed in `pages.system`, the Shell a subclass named in `layout.shell` with no stub. Pick one mechanism (publish a stub, the subclass replaces the default) for both, and for any future built-in.
