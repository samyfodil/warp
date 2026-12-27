package runtime

import (
	"io/fs"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// The nt module is CPython's posixmodule.c built for Windows, which a program whose host is a
// Windows one imports in posix's place (docs/57). It is posix's Go code over the host: nt's
// function set and constants, and what nt does differently, are here.

// ntFuncs are the functions posixmodule.c has on Windows (CPython 3.12.3).
var ntFuncs = map[string]bool{}

func lazyInit47() {
	for _, n := range strings.Fields(`_add_dll_directory _exit _getdiskusage _getfinalpathname _getfullpathname
		_getvolumepathname _path_exists _path_isdevdrive _path_isdir _path_isfile _path_islink _path_normpath
		_path_splitroot _remove_dll_directory abort access chdir chmod close closerange cpu_count device_encoding dup dup2
		execv execve fspath fstat fsync ftruncate get_blocking get_handle_inheritable get_inheritable get_terminal_size
		getcwd getcwdb getlogin getpid getppid isatty kill link listdir listdrives listmounts listvolumes lseek lstat
		mkdir open pipe putenv read readlink remove rename replace rmdir scandir set_blocking set_handle_inheritable
		set_inheritable spawnv spawnve startfile stat strerror symlink system times truncate umask unlink unsetenv
		urandom utime waitpid waitstatus_to_exitcode write`) {
		ntFuncs[n] = true
	}
}

// ntConsts are nt's integer constants: posixmodule.c's all_ins with the values of the C runtime
// CPython builds with (the UCRT's fcntl.h, process.h, stdio.h; windows.h's LOAD_LIBRARY_SEARCH_*).
var ntConsts = map[string]int64{
	"F_OK": 0, "R_OK": 4, "W_OK": 2, "X_OK": 1, "TMP_MAX": 2147483647,
	"O_RDONLY": 0, "O_WRONLY": 1, "O_RDWR": 2, "O_APPEND": 0x8, "O_CREAT": 0x100, "O_EXCL": 0x400, "O_TRUNC": 0x200,
	"O_BINARY": 0x8000, "O_TEXT": 0x4000, "O_NOINHERIT": 0x80, "O_SHORT_LIVED": 0x1000, "O_TEMPORARY": 0x40,
	"O_RANDOM": 0x10, "O_SEQUENTIAL": 0x20,
	"P_WAIT": 0, "P_NOWAIT": 1, "P_NOWAITO": 3, "P_OVERLAY": 2, "P_DETACH": 4,
	"_LOAD_LIBRARY_SEARCH_DEFAULT_DIRS": 0x1000, "_LOAD_LIBRARY_SEARCH_APPLICATION_DIR": 0x200,
	"_LOAD_LIBRARY_SEARCH_SYSTEM32": 0x800, "_LOAD_LIBRARY_SEARCH_USER_DIRS": 0x400,
	"_LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR": 0x100,
}

// ntCPUCount is nt's cpu_count: the processors the host has, None when it does not say.
func (r *Runtime) ntCPUCount() (Value, error) {
	si, ok := hostCap[hostos.SysInfo](r)
	if !ok {
		return None, nil
	}
	cpus, err := si.CPUs()
	if err != nil || len(cpus) == 0 {
		return None, nil
	}
	return Int(int64(len(cpus))), nil
}

func lazyInit48() {
	for _, n := range []string{"_path_splitroot", "_path_exists", "_path_isdir", "_path_isfile", "_path_islink", "_getdiskusage", "_getfullpathname"} {
		onlyOn("posix", n, "windows")
	}
	posixFn("_getfullpathname", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		p := newPathT("_getfullpathname", "path", false, false)
		if err := r.convertPath(p, args[0]); err != nil {
			return Value{}, err
		}
		wd, err := r.cwdPath()
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		full, err := hostos.FullPathName(p.narrow, wd, r.driveDir)
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		if p.bytes {
			return r.newBytes(full)
		}
		return r.newStr(r.fsDecode(full))
	})
	// _getdiskusage is GetDiskFreeSpaceExW of the path, else (ERROR_DIRECTORY) of the path less its
	// last component (_dirnameW); "" goes to the host as it is, naming no directory.
	posixKw("_getdiskusage", []string{"path"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("_getdiskusage", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		wf, err := winCap[hostos.WinFiles](r)
		if err != nil {
			return Value{}, err
		}
		var total, free uint64
		var herr error
		usage := func(s string) error {
			if s != "" {
				s = r.resolve(s)
			}
			return r.allowThreads(func() error {
				_, total, free, herr = wf.DiskFreeSpace(s)
				return nil
			})
		}
		if err := usage(p.narrow); err != nil {
			return Value{}, err
		}
		if winCode(herr) == winErrDirectory && wtf16Len(p.narrow) < winMaxPath {
			if err := usage(p.narrow[:max(strings.LastIndexAny(p.narrow, `\/`), 0)]); err != nil {
				return Value{}, err
			}
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		tv, err := r.newUint64(total)
		if err != nil {
			return Value{}, err
		}
		fv, err := r.newUint64(free)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{tv, fv})
	})
	posixKw("_path_splitroot", []string{"path"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("_path_splitroot", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		wide := r.fsDecode(p.narrow)
		n, ok := hostos.SkipRoot(strings.ReplaceAll(wide, "/", `\`))
		var root, tail Value
		var err error
		switch {
		case !ok:
			if root, err = r.newStr(""); err == nil {
				tail = p.obj
			}
		case n != 0:
			if root, err = r.newStr(wide[:n]); err == nil {
				tail, err = r.newStr(wide[n:])
			}
		default:
			root = p.obj
			tail, err = r.newStr("")
		}
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{r.held(root), r.held(tail)})
	})
	posixKw("_path_normpath", []string{"path"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		v := kwOr(kw, args, 0, "path", Value{})
		s, ok := r.strValue(v)
		if !ok {
			return Value{}, raise("TypeError", "expected 'str', not '%.200s'", r.typeName(v))
		}
		return r.newStr(string(pyNormpath([]rune(s), r.platform() == "windows")))
	})
	// _path_isdir and the others are the stat calls ntpath's isdir and the others make, false
	// where the stat fails.
	for _, c := range []struct {
		name   string
		follow bool
		test   func(mode uint32) bool
	}{
		{"_path_exists", true, func(uint32) bool { return true }},
		{"_path_isdir", true, func(m uint32) bool { return m&syscall.S_IFMT == syscall.S_IFDIR }},
		{"_path_isfile", true, func(m uint32) bool { return m&syscall.S_IFMT == syscall.S_IFREG }},
		{"_path_islink", false, func(m uint32) bool { return m&syscall.S_IFMT == syscall.S_IFLNK }},
	} {
		posixKw(c.name, []string{"path"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			p := newPathT(c.name, "path", false, true)
			if err := r.pathArgs(args, kw, p); err != nil {
				return Value{}, err
			}
			var fi fs.FileInfo
			var err error
			if p.fd != -1 {
				fi, err = r.fdStat(p.fd)
			} else {
				fi, err = r.statPath(p.narrow, c.follow)
			}
			if err != nil {
				return Bool(false), nil
			}
			return Bool(c.test(modeOf(fi, hostos.SysOf(fi)))), nil
		})
	}
}

// pyNormpath is CPython's _Py_normpath_and_size: windows for its MS_WINDOWS form, with SEP a
// backslash, ALTSEP a slash and a drive or \\-prefixed root kept.
func pyNormpath(path []rune, windows bool) []rune {
	n := len(path)
	if n == 0 {
		return path
	}
	b := append([]rune(nil), path...)
	sep := '/'
	if windows {
		sep = '\\'
	}
	at := func(i int) rune {
		if i < n {
			return b[i]
		}
		return 0
	}
	isSep := func(i int) bool { c := at(i); return i < n && (c == sep || windows && c == '/') }
	sepOrEnd := func(i int) bool { return i >= n || isSep(i) }
	start, p1, p2, minP2 := 0, 0, 0, 0
	lastC := rune(0)
	switch {
	case at(0) == '.' && isSep(1):
		start = 2
		for isSep(start) {
			start++
		}
		p1, p2, minP2 = start, start, start
		lastC = sep
	case windows && at(0) != 0 && at(1) == ':':
		p1, p2 = 2, 2
		minP2 = p2
		lastC = ':'
	case windows && isSep(0) && isSep(1):
		sepCount := 2
		b[0], b[1] = sep, sep
		p1, p2 = 2, 2
		for ; p1 < n && sepCount > 0; p1++ {
			if isSep(p1) {
				sepCount--
				b[p2], lastC = sep, sep
			} else {
				b[p2], lastC = b[p1], b[p1]
			}
			p2++
		}
		minP2 = p2 - 1
	case !windows && isSep(0) && isSep(1) && !isSep(2):
		p1, p2 = 2, 2
		minP2 = p2 - 1
		lastC = sep
	}
	for ; p1 < n; p1++ {
		c := b[p1]
		if windows && c == '/' {
			c = sep
		}
		switch {
		case lastC != sep:
			b[p2], lastC = c, c
			p2++
		case c == '.':
			sepAt1 := sepOrEnd(p1 + 1)
			sepAt2 := !sepAt1 && sepOrEnd(p1+2)
			switch {
			case sepAt2 && at(p1+1) == '.':
				p3 := p2
				for p3 != minP2 {
					p3--
					if b[p3] != sep {
						break
					}
				}
				for p3 != minP2 && b[p3-1] != sep {
					p3--
				}
				switch {
				case p2 == minP2 || at(p3) == '.' && at(p3+1) == '.' && isSep(p3+2):
					// The previous segment is ../ too, so this one is appended; a relative path
					// does not absorb a ../ at its start either.
					b[p2], b[p2+1] = '.', '.'
					p2 += 2
					lastC = '.'
				case b[p3] == sep:
					p2 = p3 + 1
				default:
					p2 = p3
				}
				p1++
			case sepAt1:
			default:
				b[p2], lastC = c, c
				p2++
			}
		case c == sep:
		default:
			b[p2], lastC = c, c
			p2++
		}
	}
	end := p2
	if p2 != minP2 {
		q := p2 - 1
		for q != minP2 && b[q] == sep {
			q--
		}
		end = q + 1
	}
	return b[start:end]
}

func init() { lazyInits = append(lazyInits, lazyInit47, lazyInit48) }
