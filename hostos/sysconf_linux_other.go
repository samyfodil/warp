//go:build linux && !amd64 && !arm64

package hostos

// glibc's generic Linux constants (sysdeps/unix/sysv/linux/bits/pthread_stack_min.h, bits/sigstack.h),
// for an architecture with no constants of its own here; no ILP32 environment or programming
// environment flags are known.
const (
	pthreadStackMin  = 16384
	minSigStkSz      = 2048
	sigStkSz         = 8192
	archILP32Runtime = false

	archILP32Off32Flags    = ""
	archILP32OffbigCflags  = ""
	archILP32OffbigLdflags = ""
	archLP64Flags          = ""
)

func archMinSigStackSize() int64 { return minSigStkSz }

// archCacheSysconf knows nothing (0) of the cache hierarchy.
func archCacheSysconf(int) int64 { return 0 }
