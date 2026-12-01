# Page-type logic lives in its layout; blocks go anywhere

Blocks are reusable sections that make sense on any page, so a block no longer declares where it may be placed: `Block::placements()` and `Placement` are removed and every block is offered on every page and in every `blocks` field. What only one page type has, its domain logic included (a cart loading and recalculating the visitor's items), is that type's Layout: fixed fields filled once, `resolve()`, and the React layout component. What every page has is the Shell, which by default has fixed header and footer fields rather than block lists. A system page with logic gets its own page type so it can name a Layout; there is no second way to pick one.

## Considered Options

- Keep `placements()` — the block names the page types and layout areas it fits. It existed because header and footer were block slots and type-specific sections had nowhere else to live; with layouts both have a home, and a block that knows its containers inverts the dependency (adding a layout meant editing blocks).
- A cart as a block on the cart page — the editor could delete or duplicate it, and its logic would hide inside block resolution instead of the type that needs it.
- A layout picked by the system page itself (`SystemPage::layout()`) — a second path next to the page type's, for a case a type already covers.
- Restricting a `blocks` field's kinds from the container (`Blocks::only()`) — the right direction if a limit is ever needed, kept in `docs/backlog.md` until a real layout needs it.

## Consequences

- Breaking for hosts: `placements()` overrides fail to compile, and header/footer blocks stop rendering on `DefaultShell` until the host's Shell declares them as `blocks` fields (the rows are kept). Upgrade steps in `docs/UPGRADING.md`.
- A layout is cached per locale; one that reads the visitor opts out with `cache()` returning false, or loads that data on the client.
