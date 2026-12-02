//go:build !linux && !darwin && !windows

package hostos

// realNetOrNil is nil where the real host's sockets are not ported yet.
func realNetOrNil() Net { return nil }
