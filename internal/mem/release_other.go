//go:build unix && !linux && !darwin

package mem

// release would give pages back to the system; other systems keep them until the arena is unmapped.
func release([]byte) {}
