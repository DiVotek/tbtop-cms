package cms

import "slices"

// blockRegistry is the block kinds by key and in the picker's order. It is
// read without a lock: a change (a live component published) builds a new
// registry and swaps it in.
type blockRegistry struct {
	byKind map[string]*blockEntry
	order  []string
}

// blockMap is the block kinds by key.
func (c *CMS) blockMap() map[string]*blockEntry { return c.blockReg.Load().byKind }

// blockOrderList is the block kinds in order.
func (c *CMS) blockOrderList() []string { return c.blockReg.Load().order }

// swapBlock puts entry in a copy of the registry, replacing a kind of the
// same key, and swaps the copy in. A host block is never replaced.
func (c *CMS) swapBlock(entry *blockEntry) bool {
	for {
		old := c.blockReg.Load()
		if prev, ok := old.byKind[entry.kind]; ok && prev.live == nil {
			return false
		}
		next := &blockRegistry{byKind: make(map[string]*blockEntry, len(old.byKind)+1), order: slices.Clone(old.order)}
		for k, v := range old.byKind {
			next.byKind[k] = v
		}
		if _, ok := old.byKind[entry.kind]; !ok {
			next.order = append(next.order, entry.kind)
		}
		next.byKind[entry.kind] = entry
		if c.blockReg.CompareAndSwap(old, next) {
			return true
		}
	}
}
