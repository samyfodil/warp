//go:build !unix && !windows

package hostos

// ErrnoName: a system with neither the Unix nor the Windows errno names has none.
func ErrnoName(error) string { return "" }
