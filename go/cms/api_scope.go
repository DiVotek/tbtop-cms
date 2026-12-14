package cms

import "slices"

/* What one API token may do. A token acts as its user, a CMS admin, and sees
everything that admin sees: every page, the 404 log, redirects, media. Its one
limit is read or write: a read token calls only the GET routes, a write token
every route (publish and delete included).

The token keeps it in its Sanctum abilities: ["read"] or ["read", "write"].
"*" (Sanctum's default) and "pages:write" (a PHP cms token) also write. */

// TokenAccess is what a token may do: read, or read and write.
type TokenAccess string

// The token accesses.
const (
	AccessRead  TokenAccess = "read"
	AccessWrite TokenAccess = "write"
)

// Abilities are the Sanctum abilities the token row stores.
func (a TokenAccess) Abilities() []string {
	if a == AccessWrite {
		return []string{"read", "write"}
	}

	return []string{"read"}
}

// accessOf is the access a token row's abilities grant.
func accessOf(abilities []string) TokenAccess {
	for _, writes := range []string{"write", "*", "pages:write"} {
		if slices.Contains(abilities, writes) {
			return AccessWrite
		}
	}

	return AccessRead
}

// writes reports whether the token may change anything.
func (a TokenAccess) writes() bool { return a == AccessWrite }

// appendUnique appends v unless list holds it.
func appendUnique[T comparable](list []T, v T) []T {
	if slices.Contains(list, v) {
		return list
	}

	return append(list, v)
}
