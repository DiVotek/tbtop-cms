//go:build !unix

package cms

// diskGB has no portable reading off unix (Windows): the disk tile
// shows 0, so the package still builds there.
func diskGB() (used, total float64) { return 0, 0 }
