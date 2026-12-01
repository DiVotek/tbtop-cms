# Backlog

- `Blocks::make('sidebar')->only([NavLinks::class])` — let a `blocks` field limit which kinds its picker offers. The limit belongs to the container, not the block (`placements()` was dropped for that reason). Not built until a real layout needs it.
- Autodiscover system pages (and their published replacements) from `app/SystemPages`, like `blocks.discover`, so `pages.system` needs no list. A discovered class extending a built-in replaces it as a listed one does today.
