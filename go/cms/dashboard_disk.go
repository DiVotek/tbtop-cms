package cms

import "syscall"

// diskGB is the used and total space of the disk the app runs from. The
// cms targets Linux (hosts) and macOS (development) only: no Windows build.
func diskGB() (used, total float64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(".", &st); err != nil {
		return 0, 0
	}
	const gb = 1024 * 1024 * 1024
	size := float64(st.Blocks) * float64(st.Bsize)
	free := float64(st.Bavail) * float64(st.Bsize)

	return (size - free) / gb, size / gb
}
