package hostos

import "sort"

// glibc's x86-64 constants (bits/pthread_stack_min.h, bits/sigstack.h, bits/environments.h): the
// ILP32 environments are tested for at run time.
const (
	pthreadStackMin  = 16384
	minSigStkSz      = 2048
	sigStkSz         = 8192
	archILP32Runtime = true

	archILP32Off32Flags    = "-m32"
	archILP32OffbigCflags  = "-m32 -D_LARGEFILE_SOURCE -D_FILE_OFFSET_BITS=64"
	archILP32OffbigLdflags = "-m32"
	archLP64Flags          = "-m64"
)

func cpuid(eax, ecx uint32) (a, b, c, d uint32)

// x86CPU is what glibc's cpu_features records of the processor that the cache code reads.
type x86CPU struct {
	kind          int // 1 Intel, 2 AMD (and Hygon), 3 Zhaoxin, 0 other
	maxCpuid      uint32
	family, model uint32
}

func x86Features() x86CPU {
	var c x86CPU
	a, b, cx, d := cpuid(0, 0)
	c.maxCpuid = a
	switch string([]byte{byte(b), byte(b >> 8), byte(b >> 16), byte(b >> 24), byte(d), byte(d >> 8), byte(d >> 16),
		byte(d >> 24), byte(cx), byte(cx >> 8), byte(cx >> 16), byte(cx >> 24)}) {
	case "GenuineIntel":
		c.kind = 1
	case "AuthenticAMD", "HygonGenuine":
		c.kind = 2
	case "CentaurHauls", "  Shanghai  ":
		c.kind = 3
	}
	if c.maxCpuid >= 1 {
		eax, _, _, _ := cpuid(1, 0)
		c.family = (eax >> 8) & 0x0f
		c.model = (eax >> 4) & 0x0f
		ext := (eax >> 12) & 0xf0
		if c.family == 0x0f {
			c.family += (eax >> 20) & 0xff
			c.model += ext
		} else if c.kind == 1 && c.family == 0x06 {
			c.model += ext
		}
	}
	return c
}

// archMinSigStackSize is dl_check_minsigstacksize's emulation of AT_MINSIGSTKSZ from the XSAVE
// area, for a kernel that does not give it.
func archMinSigStackSize() int64 {
	c := x86Features()
	_, _, ecx1, _ := cpuid(1, 0)
	if c.maxCpuid < 0xd || ecx1&(1<<27) == 0 {
		return minSigStkSz
	}
	size := uint32(440 + 8 + 15)
	size = (size + 15) &^ 15
	size += 64 - 16
	_, ebx, _, _ := cpuid(0xd, 0)
	return int64(size + ebx + 4)
}

// The cache sysconf names, from _SC_LEVEL1_ICACHE_SIZE: each level's size, associativity and line
// size in that order.
const (
	l1iSize = scLevel1Icache + iota
	l1iAssoc
	l1iLine
	l1dSize
	l1dAssoc
	l1dLine
	l2Size
	l2Assoc
	l2Line
	l3Size
	l3Assoc
	l3Line
	l4Size
	l4Assoc
	l4Line
)

// archCacheSysconf is __cache_sysconf over dl_init_cacheinfo (sysdeps/x86/dl-cacheinfo.h).
func archCacheSysconf(name int) int64 {
	c := x86Features()
	var handle func(int) int64
	switch c.kind {
	case 1:
		handle = func(n int) int64 { return intelCache(n, c) }
	case 2:
		handle = func(n int) int64 { return amdCache(n, c) }
	case 3:
		handle = zhaoxinCache
	default:
		return -1
	}
	switch name {
	case l1iSize, l1iLine, l1dSize, l1dAssoc, l1dLine, l2Size, l2Assoc, l2Line, l3Size, l3Assoc, l3Line:
		return handle(name)
	case l4Size:
		if c.kind == 3 {
			return -1
		}
		return handle(name)
	}
	return -1
}

type intel02 struct {
	idx, assoc, linesize byte
	rel                  int
	size                 int64
}

// intel02Known is intel_02_known: CPUID leaf 2's descriptors, by descriptor byte.
var intel02Known = []intel02{
	{0x06, 4, 32, 0, 8192}, {0x08, 4, 32, 0, 16384}, {0x09, 4, 32, 0, 32768}, {0x0a, 2, 32, 3, 8192},
	{0x0c, 4, 32, 3, 16384}, {0x0d, 4, 64, 3, 16384}, {0x0e, 6, 64, 3, 24576}, {0x21, 8, 64, 6, 262144},
	{0x22, 4, 64, 9, 524288}, {0x23, 8, 64, 9, 1048576}, {0x25, 8, 64, 9, 2097152}, {0x29, 8, 64, 9, 4194304},
	{0x2c, 8, 64, 3, 32768}, {0x30, 8, 64, 0, 32768}, {0x39, 4, 64, 6, 131072}, {0x3a, 6, 64, 6, 196608},
	{0x3b, 2, 64, 6, 131072}, {0x3c, 4, 64, 6, 262144}, {0x3d, 6, 64, 6, 393216}, {0x3e, 4, 64, 6, 524288},
	{0x3f, 2, 64, 6, 262144}, {0x41, 4, 32, 6, 131072}, {0x42, 4, 32, 6, 262144}, {0x43, 4, 32, 6, 524288},
	{0x44, 4, 32, 6, 1048576}, {0x45, 4, 32, 6, 2097152}, {0x46, 4, 64, 9, 4194304}, {0x47, 8, 64, 9, 8388608},
	{0x48, 12, 64, 6, 3145728}, {0x49, 16, 64, 6, 4194304}, {0x4a, 12, 64, 9, 6291456}, {0x4b, 16, 64, 9, 8388608},
	{0x4c, 12, 64, 9, 12582912}, {0x4d, 16, 64, 9, 16777216}, {0x4e, 24, 64, 6, 6291456}, {0x60, 8, 64, 3, 16384},
	{0x66, 4, 64, 3, 8192}, {0x67, 4, 64, 3, 16384}, {0x68, 4, 64, 3, 32768}, {0x78, 8, 64, 6, 1048576},
	{0x79, 8, 64, 6, 131072}, {0x7a, 8, 64, 6, 262144}, {0x7b, 8, 64, 6, 524288}, {0x7c, 8, 64, 6, 1048576},
	{0x7d, 8, 64, 6, 2097152}, {0x7f, 2, 64, 6, 524288}, {0x80, 8, 64, 6, 524288}, {0x82, 8, 32, 6, 262144},
	{0x83, 8, 32, 6, 524288}, {0x84, 8, 32, 6, 1048576}, {0x85, 8, 32, 6, 2097152}, {0x86, 4, 64, 6, 524288},
	{0x87, 8, 64, 6, 1048576}, {0xd0, 4, 64, 9, 524288}, {0xd1, 4, 64, 9, 1048576}, {0xd2, 4, 64, 9, 2097152},
	{0xd6, 8, 64, 9, 1048576}, {0xd7, 8, 64, 9, 2097152}, {0xd8, 8, 64, 9, 4194304}, {0xdc, 12, 64, 9, 2097152},
	{0xdd, 12, 64, 9, 4194304}, {0xde, 12, 64, 9, 8388608}, {0xe2, 16, 64, 9, 2097152}, {0xe3, 16, 64, 9, 4194304},
	{0xe4, 16, 64, 9, 8388608}, {0xea, 24, 64, 9, 12582912}, {0xeb, 24, 64, 9, 18874368}, {0xec, 24, 64, 9, 25165824},
}

// leaf4 walks CPUID leaf 4 (deterministic cache parameters) for the folded name's cache.
func leaf4(name, folded int, level4 bool) (int64, bool) {
	for round := uint32(0); ; round++ {
		eax, ebx, ecx, _ := cpuid(4, round)
		typ := eax & 0x1f
		if typ == 0 {
			return 0, false
		}
		level := (eax >> 5) & 0x7
		if level == 1 && typ == 1 && folded == 3 || level == 1 && typ == 2 && folded == 0 ||
			level == 2 && folded == 6 || level == 3 && folded == 9 || level4 && level == 4 && folded == 12 {
			switch name - scLevel1Icache - folded {
			case 0:
				return int64(((ebx >> 22) + 1) * (((ebx >> 12) & 0x3ff) + 1) * ((ebx & 0xfff) + 1) * (ecx + 1)), true
			case 1:
				return int64((ebx >> 22) + 1), true
			}
			return int64((ebx & 0xfff) + 1), true
		}
	}
}

// intelCheckWord is intel_check_word: one register of CPUID leaf 2.
func intelCheckWord(name int, value uint32, hasL2, noL23 *bool, c x86CPU) int64 {
	if value&0x80000000 != 0 {
		return 0
	}
	folded := (name - scLevel1Icache) / 3 * 3
	for value != 0 {
		b := byte(value)
		switch {
		case b == 0x40:
			*noL23 = true
			if folded == 9 {
				return 0
			}
		case b == 0xff:
			if v, ok := leaf4(name, folded, true); ok {
				return v
			}
			return -1
		default:
			if b == 0x49 && folded == 9 && c.family == 15 && c.model == 6 {
				name = l2Size + (name - l3Size)
				folded = 6
			}
			i := sort.Search(len(intel02Known), func(i int) bool { return intel02Known[i].idx >= b })
			if i < len(intel02Known) && intel02Known[i].idx == b {
				f := intel02Known[i]
				if f.rel == folded {
					switch name - scLevel1Icache - folded {
					case 0:
						return f.size
					case 1:
						return int64(f.assoc)
					}
					return int64(f.linesize)
				}
				if f.rel == 6 {
					*hasL2 = true
				}
			}
		}
		value >>= 8
	}
	return 0
}

func intelCache(name int, c x86CPU) int64 {
	if c.maxCpuid < 2 {
		return -1
	}
	var hasL2, noL23 bool
	eax, ebx, ecx, edx := cpuid(2, 0)
	if eax&0xff != 1 {
		return intelCheckWord(name, 0xff, &hasL2, &noL23, c)
	}
	for _, r := range []uint32{eax &^ 0xff, ebx, ecx, edx} {
		if v := intelCheckWord(name, r, &hasL2, &noL23, c); v != 0 {
			return v
		}
	}
	if name >= l2Size && name <= l3Line && noL23 {
		return -1
	}
	return 0
}

func zhaoxinCache(name int) int64 {
	v, _ := leaf4(name, (name-scLevel1Icache)/3*3, false)
	return v
}

// amdAssoc is the legacy CPUID 0x80000006 associativity encoding.
func amdAssoc(code uint32, size, line uint32) int64 {
	switch code {
	case 0, 1, 2, 4:
		return int64(code)
	case 6:
		return 8
	case 8:
		return 16
	case 10:
		return 32
	case 11:
		return 48
	case 12:
		return 64
	case 13:
		return 96
	case 14:
		return 128
	case 15:
		return int64(size / line)
	}
	return 0
}

func amdCache(name int, c x86CPU) int64 {
	if name > l3Line {
		return 0
	}
	maxCpuid, _, _, _ := cpuid(0x80000000, 0)
	if maxCpuid >= 0x8000001d {
		count := uint32(1)
		switch {
		case name >= l3Size:
			count = 3
		case name >= l2Size:
			count = 2
		case name >= l1dSize:
			count = 0
		}
		_, ebx, ecx, _ := cpuid(0x8000001d, count)
		if ecx != 0 {
			switch name {
			case l1iAssoc, l1dAssoc, l2Assoc, l3Assoc:
				return int64(((ebx >> 22) & 0x3ff) + 1)
			case l1iLine, l1dLine, l2Line, l3Line:
				return int64((ebx & 0xfff) + 1)
			}
			return int64((((ebx >> 22) & 0x3ff) + 1) * ((ebx & 0xfff) + 1) * (ecx + 1))
		}
	}
	fn := uint32(0x80000005)
	if name >= l2Size {
		fn++
	}
	if maxCpuid < fn {
		return 0
	}
	_, _, ecx, edx := cpuid(fn, 0)
	if name < l1dSize {
		name += l1dSize - l1iSize
		ecx = edx
	}
	switch name {
	case l1dSize:
		return int64((ecx >> 14) & 0x3fc00)
	case l1dAssoc:
		ecx >>= 16
		if ecx&0xff == 0xff {
			return int64((ecx << 2) & 0x3fc00)
		}
		return int64(ecx & 0xff)
	case l1dLine:
		return int64(ecx & 0xff)
	case l2Size:
		if ecx&0xf000 == 0 {
			return 0
		}
		return int64((ecx >> 6) & 0x3fffc00)
	case l2Assoc:
		return amdAssoc((ecx>>12)&0xf, (ecx>>6)&0x3fffc00, ecx&0xff)
	case l2Line:
		if ecx&0xf000 == 0 {
			return 0
		}
		return int64(ecx & 0xff)
	case l3Size:
		if edx&0xf000 == 0 {
			return 0
		}
		total := int64((edx & 0x3ffc0000) << 1)
		var threads uint32
		if maxCpuid >= 0x80000008 {
			_, _, ecx8, _ := cpuid(0x80000008, 0)
			threads = (ecx8 & 0xff) + 1
		}
		if threads == 0 {
			_, ebx1, _, edx1 := cpuid(1, 0)
			if edx1&(1<<28) != 0 {
				threads = (ebx1 >> 16) & 0xff
			}
		}
		var perThread int64
		if threads > 0 {
			perThread = total / int64(threads)
		}
		if c.family >= 0x17 {
			eax, _, _, _ := cpuid(0x8000001d, 3)
			return perThread * int64(((eax>>14)&0xfff)+1)
		}
		return perThread
	case l3Assoc:
		return amdAssoc((edx>>12)&0xf, (edx&0x3ffc0000)<<1, edx&0xff)
	case l3Line:
		if edx&0xf000 == 0 {
			return 0
		}
		return int64(edx & 0xff)
	}
	return -1
}
