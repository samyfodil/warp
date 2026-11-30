//go:build (linux || darwin) && (amd64 || arm64)

package execmem

// call runs the code at fn, which takes nothing, clobbers only the result register and returns a
// word in it: the tests' way to run what Map placed.
//
//go:noescape
func call(fn *byte) uint64
