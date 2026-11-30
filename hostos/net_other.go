//go:build !linux && !darwin

package hostos

// realNetOrNil is nil where the real host's sockets are not ported yet.
func realNetOrNil() Net { return nil }
