package hostos

// glibc's aarch64 constants (bits/pthread_stack_min.h, bits/sigstack.h); its ILP32 environments are
// known absent and it defines no programming environment flags.
const (
	pthreadStackMin  = 131072
	minSigStkSz      = 5120
	sigStkSz         = 16384
	archILP32Runtime = false

	archILP32Off32Flags    = ""
	archILP32OffbigCflags  = ""
	archILP32OffbigLdflags = ""
	archLP64Flags          = ""
)

func ctrEL0() uint64

func archMinSigStackSize() int64 { return minSigStkSz }

// archCacheSysconf is aarch64's sysconf for the cache names: the level 1 line sizes from CTR_EL0,
// the smallest in the hierarchy; nothing (0) known of the rest.
func archCacheSysconf(name int) int64 {
	switch name {
	case scLevel1Icache + 2:
		return 4 << (ctrEL0() & 0xf)
	case scLevel1Icache + 5:
		return 4 << ((ctrEL0() >> 16) & 0xf)
	}
	return 0
}
