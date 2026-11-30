package execmem

// flushICache makes n bytes written at rw what instruction fetch sees at rx, the same memory: the
// data cache cleaned to the point of unification by rw's lines, then the instruction cache
// invalidated by rx's, as the kernel does for a page it makes executable.
//
//go:noescape
func flushICache(rw, rx *byte, n int)
