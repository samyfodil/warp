//go:build !unix

package mem

// No address-space reservation off unix, so the arena grows by make+copy and the cap
// bounds the ARENA but not process RSS (~2x the cap at the final grow). Add a platform reserve()
// if a non-unix host ever needs the cap to be a real memory bound.
func reserve(uintptr) []byte { return nil }

func releaseWith(*Memory, []byte) {}
