//go:build !unix && !windows

package mem

// No address-space reservation on this system, so the arena grows by make+copy and the cap
// bounds the ARENA but not process RSS (~2x the cap at the final grow). Add a platform reserve()
// if such a host ever needs the cap to be a real memory bound.
func reserve(uintptr) []byte { return nil }

func commit([]byte, uintptr) bool { return true }

func unreserve([]byte) {}

func decommit([]byte) error { return nil }

func releaseWith(*Memory, []byte) {}

func release([]byte) {}
