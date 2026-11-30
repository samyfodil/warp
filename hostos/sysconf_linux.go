package hostos

import (
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// sysconf(3), confstr(3), pathconf(3) and fpathconf(3) as glibc 2.39 answers them on Linux
// (sysdeps/unix/sysv/linux/sysconf.c over sysdeps/posix/sysconf.c, posix/confstr.c,
// sysdeps/unix/sysv/linux/pathconf.c): the library's constants from glibcconf_linux.go, the rest
// computed as glibc computes it, from the process's limits, the kernel's auxiliary vector, /proc,
// /sys and the processor. GETCONF_DIR is Debian's and Ubuntu's build of glibc.

// The sysconf names computed here (<bits/confname.h>).
const (
	scArgMax         = 0
	scChildMax       = 1
	scClkTck         = 2
	scNgroupsMax     = 3
	scOpenMax        = 4
	scPagesize       = 30
	scSigqueueMax    = 34
	scThreadStackMin = 75
	scNprocConf      = 83
	scNprocOnln      = 84
	scPhysPages      = 85
	scAvphysPages    = 86
	scCharMax        = 102
	scCharMin        = 103
	scLevel1Icache   = 185
	scLevel4Linesize = 199
	scMinsigstksz    = 249
	scSigstksz       = 250
)

// The ILP32 programming environments, which a 64-bit x86 glibc tests for at run time; their
// sysconf names by group (XBS5, V6, V7) and offset (ILP32_OFF32, ILP32_OFFBIG).
var ilp32Specs = map[int]string{125: "ILP32_OFF32", 126: "ILP32_OFFBIG", 176: "ILP32_OFF32", 177: "ILP32_OFFBIG",
	237: "ILP32_OFF32", 238: "ILP32_OFFBIG"}

const getconfDir = "/usr/lib/getconf"

// checkSpec is __sysconf_check_spec: 1 when GETCONF_DIR has the environment's file.
func checkSpec(spec string) int64 {
	dir := os.Getenv("GETCONF_DIR")
	if dir == "" || os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() {
		dir = getconfDir
	}
	if _, err := os.Stat(dir + "/POSIX_V6_" + spec); err == nil {
		return 1
	}
	return -1
}

func rlimitLong(resource int) (int64, bool) {
	var r unix.Rlimit
	if unix.Getrlimit(resource, &r) != nil {
		return 0, false
	}
	return int64(r.Cur), true
}

// auxv is the kernel's auxiliary vector entry typ, 0 when it has none.
func auxv(typ uintptr) uintptr {
	vec, err := unix.Auxv()
	if err != nil {
		return 0
	}
	for _, e := range vec {
		if e[0] == typ {
			return e[1]
		}
	}
	return 0
}

const (
	atPagesz      = 6
	atClktck      = 17
	atMinsigstksz = 51
)

// minSigStackSize is GLRO(dl_minsigstacksize): the kernel's AT_MINSIGSTKSZ, else the
// processor's (x86, from its XSAVE area), else MINSIGSTKSZ.
func minSigStackSize() int64 {
	if v := auxv(atMinsigstksz); v != 0 {
		return int64(v)
	}
	return archMinSigStackSize()
}

func procLong(path string) (int64, bool) {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return 0, false
	}
	s := string(b)
	if len(s) > 31 {
		s = s[:31]
	}
	s = strings.TrimSuffix(s, "\n")
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// sysfsCPUs is read_sysfs_file: the CPUs a list of ranges ("0-3,8") names, 0 when unreadable.
func sysfsCPUs(path string) int64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	line, _, _ := strings.Cut(string(b), "\n")
	var total int64
	for _, part := range strings.Split(line, ",") {
		lo, hi, ranged := strings.Cut(part, "-")
		n, err := strconv.ParseUint(lo, 10, 64)
		if err != nil {
			return 0
		}
		m := n
		if ranged {
			if m, err = strconv.ParseUint(hi, 10, 64); err != nil {
				return 0
			}
		}
		if m >= n {
			total += int64(m - n + 1)
		}
	}
	return total
}

// nprocsFallback is get_nprocs_fallback: /proc/stat's cpuN lines, the affinity mask, else 2.
func nprocsFallback() int64 {
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		var n int64
		for _, l := range strings.Split(string(b), "\n") {
			if !strings.HasPrefix(l, "cpu") {
				break
			}
			if len(l) > 3 && l[3] >= '0' && l[3] <= '9' {
				n++
			}
		}
		if n != 0 {
			return n
		}
	}
	var set unix.CPUSet
	if unix.SchedGetaffinity(0, &set) == nil {
		if n := set.Count(); n != 0 {
			return int64(n)
		}
	}
	return 2
}

// sysinfoPages is sysinfo_mempages: num units of unit bytes, in pages.
func sysinfoPages(num uint64, unit uint32) int64 {
	ps := uint64(os.Getpagesize())
	for unit > 1 && ps > 1 {
		unit >>= 1
		ps >>= 1
	}
	num *= uint64(unit)
	for ps > 1 {
		ps >>= 1
		num >>= 1
	}
	return int64(num)
}

func (realProc) Sysconf(name int) (int64, error) {
	switch {
	case name >= scLevel1Icache && name <= scLevel4Linesize:
		return archCacheSysconf(name), nil
	case ilp32Specs[name] != "" && archILP32Runtime:
		return checkSpec(ilp32Specs[name]), nil
	}
	switch name {
	case scArgMax:
		if cur, ok := rlimitLong(unix.RLIMIT_STACK); ok {
			limit := max(131072, int64(uint64(cur)/4))
			return min(limit, 6*1024*1024), nil
		}
		return 131072, nil
	case scChildMax:
		if cur, ok := rlimitLong(unix.RLIMIT_NPROC); ok {
			return cur, nil
		}
		return -1, nil
	case scClkTck:
		if v := auxv(atClktck); v != 0 {
			return int64(v), nil
		}
		return 100, nil
	case scNgroupsMax:
		if n, ok := procLong("/proc/sys/kernel/ngroups_max"); ok {
			return n, nil
		}
		return 65536, nil
	case scOpenMax:
		if cur, ok := rlimitLong(unix.RLIMIT_NOFILE); ok {
			return int64(int32(cur)), nil
		}
		return 256, nil
	case scPagesize:
		if v := auxv(atPagesz); v != 0 {
			return int64(v), nil
		}
		return int64(os.Getpagesize()), nil
	case scSigqueueMax:
		if cur, ok := rlimitLong(unix.RLIMIT_SIGPENDING); ok {
			return cur, nil
		}
		if n, ok := procLong("/proc/sys/kernel/rtsig-max"); ok {
			return n, nil
		}
		return -1, nil
	case scThreadStackMin:
		return max(minSigStackSize(), pthreadStackMin), nil
	case scNprocConf:
		if n := sysfsCPUs("/sys/devices/system/cpu/possible"); n != 0 {
			return n, nil
		}
		return nprocsFallback(), nil
	case scNprocOnln:
		if n := sysfsCPUs("/sys/devices/system/cpu/online"); n != 0 {
			return n, nil
		}
		return nprocsFallback(), nil
	case scPhysPages, scAvphysPages:
		var si unix.Sysinfo_t
		unix.Sysinfo(&si)
		if name == scPhysPages {
			return sysinfoPages(uint64(si.Totalram), si.Unit), nil
		}
		return sysinfoPages(uint64(si.Freeram), si.Unit), nil
	case scCharMax:
		if charSigned {
			return math.MaxInt8, nil
		}
		return math.MaxUint8, nil
	case scCharMin:
		if charSigned {
			return math.MinInt8, nil
		}
		return 0, nil
	case scMinsigstksz:
		return minSigStackSize(), nil
	case scSigstksz:
		return max(max(minSigStackSize(), minSigStkSz)*4, sigStkSz), nil
	}
	if v, ok := glibcSysconf[name]; ok {
		return v, nil
	}
	return -1, syscall.EINVAL
}

// charSigned is whether the C ABI's plain char is signed, as on x86, LoongArch and MIPS; ARM, POWER,
// RISC-V and s390x make it unsigned.
const charSigned = runtime.GOARCH == "amd64" || runtime.GOARCH == "386" || runtime.GOARCH == "loong64" ||
	runtime.GOARCH == "mips" || runtime.GOARCH == "mipsle" || runtime.GOARCH == "mips64" || runtime.GOARCH == "mips64le"

// The confstr names computed here.
const (
	csV6WidthEnvs = 1
	csGNULibc     = 2
	csGNUPthread  = 3
	csV5WidthEnvs = 4
	csV7WidthEnvs = 5
)

// ilp32Flags are the ILP32 environments' CFLAGS and LDFLAGS confstr names (XBS5, V6, V7) and the
// V7 sysconf name that says whether the environment is there.
var ilp32Flags = map[int]struct {
	spec  int
	flags string
}{
	1100: {237, archILP32Off32Flags}, 1116: {237, archILP32Off32Flags}, 1132: {237, archILP32Off32Flags},
	1101: {237, archILP32Off32Flags}, 1117: {237, archILP32Off32Flags}, 1133: {237, archILP32Off32Flags},
	1104: {238, archILP32OffbigCflags}, 1120: {238, archILP32OffbigCflags}, 1136: {238, archILP32OffbigCflags},
	1105: {238, archILP32OffbigLdflags}, 1121: {238, archILP32OffbigLdflags}, 1137: {238, archILP32OffbigLdflags},
}

// lp64Flags are the LP64_OFF64 environments' CFLAGS and LDFLAGS confstr names.
var lp64Flags = map[int]bool{1108: true, 1109: true, 1124: true, 1125: true, 1140: true, 1141: true}

// Confstr is confstr: ok false (errno unchanged) where glibc answers 0 bytes. warp links no C
// library, so the names that give glibc's and its thread library's versions are not known to it.
func (p realProc) Confstr(name int) (string, bool, error) {
	switch name {
	case csGNULibc, csGNUPthread:
		return "", false, syscall.EINVAL
	case csV5WidthEnvs, csV6WidthEnvs, csV7WidthEnvs:
		prefix, specs := map[int]string{csV5WidthEnvs: "XBS5", csV6WidthEnvs: "POSIX_V6", csV7WidthEnvs: "POSIX_V7"}[name],
			map[int][2]int{csV5WidthEnvs: {125, 126}, csV6WidthEnvs: {176, 177}, csV7WidthEnvs: {237, 238}}[name]
		var envs []string
		for i, sc := range specs {
			if v, _ := p.Sysconf(sc); v > 0 {
				envs = append(envs, prefix+"_"+[]string{"ILP32_OFF32", "ILP32_OFFBIG"}[i])
			}
		}
		envs = append(envs, prefix+"_LP64_OFF64")
		return strings.Join(envs, "\n"), true, nil
	}
	if f, ok := ilp32Flags[name]; ok {
		if v, _ := p.Sysconf(f.spec); v < 0 || !archILP32Runtime {
			return "", true, nil
		}
		return f.flags, true, nil
	}
	if lp64Flags[name] {
		return archLP64Flags, true, nil
	}
	if v, ok := glibcConfstr[name]; ok {
		return v, true, nil
	}
	return "", false, syscall.EINVAL
}

// The pathconf names (<bits/confname.h>).
const (
	pcLinkMax         = 0
	pcNameMax         = 3
	pcChownRestricted = 6
	pcAsyncIO         = 10
	pcFilesizebits    = 13
	pcRecMinXferSize  = 16
	pcRecXferAlign    = 17
	pcAllocSizeMin    = 18
	pc2Symlinks       = 20
)

// pathconfConst are the pathconf answers that are glibc's constants on Linux.
var pathconfConst = map[int]int64{1: 255, 2: 255, 4: 4096, 5: 4096, 7: 1, 8: 0, 9: -1, 11: -1, 12: -1, 14: -1, 15: -1,
	19: -1}

func (realProc) Pathconf(path string, name int) (int64, error) {
	if path == "" {
		return -1, syscall.ENOENT
	}
	return pathconf(name, func(st *unix.Statfs_t) error { return unix.Statfs(path, st) },
		func(st *unix.Stat_t) error { return unix.Stat(path, st) }, path, -1)
}

func (realProc) Fpathconf(fd, name int) (int64, error) {
	if fd < 0 {
		return -1, syscall.EBADF
	}
	return pathconf(name, func(st *unix.Statfs_t) error { return unix.Fstatfs(fd, st) },
		func(st *unix.Stat_t) error { return unix.Fstat(fd, st) }, "", fd)
}

// pathconf is __pathconf and __fpathconf over the file's statfs and stat.
func pathconf(name int, statfs func(*unix.Statfs_t) error, stat func(*unix.Stat_t) error, path string, fd int) (int64, error) {
	var fs unix.Statfs_t
	fsErr := func() (int64, error, bool) {
		if err := statfs(&fs); err != nil {
			if err == syscall.ENOSYS {
				return 0, nil, false
			}
			return -1, err, true
		}
		return 0, nil, false
	}
	switch name {
	case pcLinkMax:
		if err := statfs(&fs); err != nil {
			if err == syscall.ENOSYS {
				return 127, nil
			}
			return -1, err
		}
		return statfsLinkMax(&fs, stat), nil
	case pcFilesizebits:
		if err := statfs(&fs); err != nil {
			if err == syscall.ENOSYS {
				return 32, nil
			}
			return -1, err
		}
		return statfsFilesizeMax(fs.Type), nil
	case pc2Symlinks:
		if err := statfs(&fs); err != nil {
			if err == syscall.ENOSYS {
				return 1, nil
			}
			return -1, err
		}
		switch fs.Type {
		case 0xadf5, 0x1badface, 0x28cd3d45, 0x1cd1, 0x414a53, 0x072959, 0x4d44, 0x5346544e, 0x002f, 0x7275:
			return 0, nil
		}
		return 1, nil
	case pcChownRestricted:
		if v, err, done := fsErr(); done {
			return v, err
		}
		return 1, nil
	case pcNameMax:
		if err := statfs(&fs); err != nil {
			if err == syscall.ENOSYS {
				return 255, nil
			}
			return -1, err
		}
		return int64(fs.Namelen), nil
	case pcAsyncIO:
		var st unix.Stat_t
		if stat(&st) != nil {
			return -1, nil
		}
		if m := st.Mode & unix.S_IFMT; m != unix.S_IFREG && m != unix.S_IFBLK {
			return -1, nil
		}
		return 1, nil
	case pcRecMinXferSize, pcRecXferAlign, pcAllocSizeMin:
		if err := statfs(&fs); err != nil {
			return -1, err
		}
		if name == pcRecMinXferSize {
			return int64(fs.Bsize), nil
		}
		if fs.Frsize != 0 {
			return int64(fs.Frsize), nil
		}
		return int64(fs.Bsize), nil
	}
	if v, ok := pathconfConst[name]; ok {
		return v, nil
	}
	return -1, syscall.EINVAL
}

// statfsLinkMax is __statfs_link_max: LINK_MAX by file system, ext4 told from ext2 and ext3 by
// its sysfs entry, else by /proc/mounts.
func statfsLinkMax(fs *unix.Statfs_t, stat func(*unix.Stat_t) error) int64 {
	switch fs.Type {
	case 0xef53:
		return distinguishExtX(stat)
	case 0xf2f52010:
		return 32000
	case 0x137f, 0x138f:
		return 250
	case 0x2468, 0x2478:
		return 65530
	case 0x012ff7b4, 0x012ff7b5, 0x012ff7b6:
		return 126
	case 0x012ff7b7:
		return 10000
	case 0x00011954, 0x54190100:
		return 32000
	case 0x52654973:
		return 64535
	case 0x58465342:
		return 2147483647
	case 0x0bd00bd0:
		return 65000
	}
	return 127
}

func distinguishExtX(stat func(*unix.Stat_t) error) int64 {
	var st unix.Stat_t
	if stat(&st) != nil {
		return 32000
	}
	link, err := os.Readlink("/sys/dev/block/" + strconv.FormatUint(uint64(unix.Major(st.Dev)), 10) + ":" +
		strconv.FormatUint(uint64(unix.Minor(st.Dev)), 10))
	if err == nil {
		base := link[strings.LastIndexByte(link, '/')+1:]
		if _, err := os.Stat("/sys/fs/ext4/" + base); err == nil {
			return 65000
		}
		return 32000
	}
	mounts, err := os.ReadFile("/proc/mounts")
	if err != nil {
		if mounts, err = os.ReadFile("/etc/mtab"); err != nil {
			return 32000
		}
	}
	for _, l := range strings.Split(string(mounts), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || (f[2] != "ext2" && f[2] != "ext3" && f[2] != "ext4") {
			continue
		}
		var fst unix.Stat_t
		if unix.Stat(unescapeMount(f[1]), &fst) == nil && fst.Dev == st.Dev {
			if f[2] == "ext4" {
				return 65000
			}
			break
		}
	}
	return 32000
}

// unescapeMount undoes getmntent's octal escapes (\040 for a space).
func unescapeMount(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// statfsFilesizeMax is __statfs_filesize_max.
func statfsFilesizeMax(typ int64) int64 {
	switch typ {
	case 0xf2f52010:
		return 256
	case 0x9123683e:
		return 255
	case 0xef53, 0x00011954, 0x54190100, 0x52654973, 0x58465342, 0x517b, 0x5346544e, 0x15013346, 0x3153464a,
		0xa501fcf5, 0x27e0eb, 0x0bd00bd0:
		return 64
	}
	return 32
}
