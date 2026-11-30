//go:build !amd64 && !arm64

package jitcore

// Table is the kernel table's address: none on this architecture.
func Table() uint64 { return 0 }

// DrainJobs is never reached on this architecture: no function has baseline code.
func DrainJobs(arena []byte, st *DrainState) uint64 {
	panic("jitcore: DrainJobs on a host with no baseline backend")
}
