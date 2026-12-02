//go:build !windows

package hostos

// winError: only a Windows system's calls fail with its codes.
func winError(error) (uint32, bool) { return 0, false }
