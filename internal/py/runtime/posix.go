package runtime

import (
	"io"
	"io/fs"
	"math"
	"math/big"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/value"
)

// posix is CPython's Modules/posixmodule.c over the host the runtime was given (docs/56 §7.49):
// paths resolve against the program's own working directory, descriptors are the runtime's table
// over the host's files (0 to 2 the program's streams), and errors are the OSError subclasses
// their errno names. CPython's os.py runs on top unchanged.

// pyFD is one open descriptor. Descriptors a dup made share refs, so closing one keeps the file.
type pyFD struct {
	f           hostos.File
	std         int // 0, 1 or 2 for the program's streams; -1 for a file
	refs        *int
	inheritable bool
	// nonblock is O_NONBLOCK, which the descriptors of one open file description share.
	nonblock *bool
	// waits is whether a read or write can block (fdIO): 0 not known yet, 1 no, 2 yes.
	waits int8
}

func (d *pyFD) blocking() bool { return !*d.nonblock }

// exitError ends a run at once with its code: os._exit.
type exitError struct{ code int }

func (e *exitError) Error() string { return "py: _exit" }

// fdIOCap is the host's descriptor I/O (hostos.FdIO); ENOSYS when it has none.
func (r *Runtime) fdIOCap() (hostos.FdIO, error) {
	f, ok := hostCap[hostos.FdIO](r)
	if !ok {
		return nil, syscall.ENOSYS
	}
	return f, nil
}

// hostPipe is a pipe of the host's (hostos.Piper), its descriptors close-on-exec and blocking.
func (r *Runtime) hostPipe(flags int) (hostos.File, hostos.File, error) {
	p, ok := hostCap[hostos.Piper](r)
	if !ok {
		return nil, nil, syscall.ENOSYS
	}
	return p.Pipe(flags | syscall.O_CLOEXEC)
}

// fdTransfer is the host's in-kernel transfers (hostos.FdTransfer); ENOSYS when it has none.
func (r *Runtime) fdTransfer() (hostos.FdTransfer, error) {
	t, ok := hostCap[hostos.FdTransfer](r)
	if !ok {
		return nil, syscall.ENOSYS
	}
	return t, nil
}

// poller is the host's poll (hostos.Poller); ENOSYS when it has none.
func (r *Runtime) poller() (hostos.Poller, error) {
	p, ok := hostCap[hostos.Poller](r)
	if !ok {
		return nil, syscall.ENOSYS
	}
	return p, nil
}

// hostFcntl is fcntl(2) of host descriptor h through the host's FileControl; ENOSYS without one.
func (r *Runtime) hostFcntl(h, cmd, arg int) (int, error) {
	fc, ok := hostCap[hostos.FileControl](r)
	if !ok {
		return 0, syscall.ENOSYS
	}
	return fc.Fcntl(h, cmd, arg)
}

// hostCap is capability C of the host's Proc (docs/57); false when the host lacks it.
func hostCap[C any](r *Runtime) (C, bool) {
	c, ok := any(r.hostOS().Proc).(C)
	return c, ok
}

// hostOS is the host the program reaches, with the standard library mounted at sys._stdlib_dir:
// files the program reads whatever the host grants (docs/56 §7.94).
func (r *Runtime) hostOS() *hostos.Host {
	if r.host == nil {
		h := r.opts.Host
		if h == nil {
			h = hostos.None()
		}
		mounted := *h
		mounted.FS = hostos.Mount(h.FS, r.stdlibDir(), stdlib.FS())
		r.host = &mounted
	}
	return r.host
}

// prefix is sys.prefix: Config.Prefix, else what CPython's build installs to.
func (r *Runtime) prefix() string {
	switch {
	case r.opts.Config.Prefix != "":
		return r.opts.Config.Prefix
	case goruntime.GOOS == "windows":
		return `C:\Python312`
	}
	return "/usr/local"
}

// inStdlib reports whether file is one of the standard library's, under sys._stdlib_dir.
func (r *Runtime) inStdlib(file string) bool {
	dir := r.stdlibDir()
	return strings.HasPrefix(file, dir+string(filepath.Separator))
}

// stdlibDir is sys._stdlib_dir, where the standard library is: <prefix>/lib/python3.12, or
// <prefix>\Lib on Windows.
func (r *Runtime) stdlibDir() string {
	if goruntime.GOOS == "windows" {
		return filepath.Join(r.prefix(), "Lib")
	}
	return filepath.Join(r.prefix(), "lib", "python3.12")
}

// cwdPath is the program's working directory: what chdir set, else the host's, else the host's
// error (a host without one).
func (r *Runtime) cwdPath() (string, error) {
	if r.cwd == "" {
		wd, err := r.hostOS().Proc.Getwd()
		if err != nil {
			return "", err
		}
		r.cwd = wd
	}
	return r.cwd, nil
}

// resolve is p against the program's working directory; without one the host resolves it.
func (r *Runtime) resolve(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	wd, err := r.cwdPath()
	if err != nil {
		return p
	}
	return wd + string(filepath.Separator) + p
}

// fsEncode is a str path's bytes, as os.fsencode makes them: a surrogate surrogateescape made
// stands for its byte.
func (r *Runtime) fsEncode(s string) (string, error) {
	if plainUTF8(s) {
		return s, nil
	}
	out, err := r.encodeStr(utf8Encoder, s, "surrogateescape")
	return out, r.uniErr(err)
}

// fsDecode is a path's bytes as a str, as os.fsdecode makes it: a byte that is not UTF-8 becomes
// the surrogate U+DC80 plus it, which never fails.
func (r *Runtime) fsDecode(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	out, _, _ := r.decodeStr(utf8Decoder, s, "surrogateescape", true)
	return out
}

// fsPath is a path argument as bytes for the host: a str, bytes or os.PathLike; asBytes says the
// caller gave bytes, so names come back as bytes.
func (r *Runtime) fsPath(v Value, fn string) (string, bool, error) {
	p := newPathT(fn, "path", false, false)
	err := r.convertPath(p, v)
	return p.narrow, p.bytes, err
}

// fsName is a name the host gave, as str or as bytes.
func (r *Runtime) fsName(s string, asBytes bool) (Value, error) {
	if asBytes {
		return r.newBytes(s)
	}
	return r.newStr(r.fsDecode(s))
}

func (r *Runtime) fdTable() map[int]*pyFD {
	if r.fds == nil {
		r.fds = map[int]*pyFD{}
		for i := range 3 {
			one := 1
			r.fds[i] = &pyFD{std: i, refs: &one, inheritable: true, nonblock: new(bool)}
		}
	}
	return r.fds
}

func (r *Runtime) fdOf(v Value) (*pyFD, int, error) {
	n, err := r.clinicInt(v)
	if err != nil {
		return nil, 0, err
	}
	d, ok := r.fdTable()[n]
	if !ok {
		return nil, n, r.osErr(syscall.EBADF)
	}
	return d, n, nil
}

// newFD gives f the lowest descriptor free, as open(2) does.
func (r *Runtime) newFD(d *pyFD) int {
	if d.nonblock == nil {
		d.nonblock = new(bool)
	}
	t := r.fdTable()
	n := r.fdLow
	for ; ; n++ {
		if _, used := t[n]; !used {
			break
		}
	}
	t[n] = d
	r.fdLow = n + 1
	return n
}

func (r *Runtime) closeFD(n int) error {
	d, ok := r.fdTable()[n]
	if !ok {
		return syscall.EBADF
	}
	delete(r.fds, n)
	r.fdLow = min(r.fdLow, n)
	*d.refs--
	if *d.refs > 0 || d.f == nil {
		return nil
	}
	return d.f.Close()
}

// stdStream is what descriptor 0, 1 or 2 reads from or writes to.
func (r *Runtime) stdStream(n int) any {
	switch n {
	case 0:
		return r.opts.In
	case 1:
		return r.opts.Out
	}
	return r.opts.Err
}

// strerror is the C library's message for an errno: Go's, capitalized as glibc's are.
func strerror(no syscall.Errno) string {
	s := no.Error()
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// stat_result's fields: the sequence (three unnamed integer times), then the named-only ones.
var statSeq = []string{"st_mode", "st_ino", "st_dev", "st_nlink", "st_uid", "st_gid", "st_size", "", "", ""}

func statExtra() []string {
	ex := []string{"st_atime", "st_mtime", "st_ctime", "st_atime_ns", "st_mtime_ns", "st_ctime_ns", "st_blksize", "st_blocks", "st_rdev"}
	if goruntime.GOOS == "darwin" {
		ex = append(ex, "st_flags", "st_gen", "st_birthtime")
	}
	return ex
}

// modeOf is a FileInfo's st_mode: the host's when it says, else made from Go's mode.
func modeOf(fi fs.FileInfo, sys hostos.StatSys) uint32 {
	if sys.Mode != 0 {
		return sys.Mode
	}
	m := fi.Mode()
	mode := uint32(m.Perm())
	switch {
	case m.IsDir():
		mode |= syscall.S_IFDIR
	case m&fs.ModeSymlink != 0:
		mode |= syscall.S_IFLNK
	case m&fs.ModeNamedPipe != 0:
		mode |= syscall.S_IFIFO
	case m&fs.ModeSocket != 0:
		mode |= syscall.S_IFSOCK
	case m&fs.ModeCharDevice != 0:
		mode |= syscall.S_IFCHR
	case m&fs.ModeDevice != 0:
		mode |= syscall.S_IFBLK
	default:
		mode |= syscall.S_IFREG
	}
	if m&fs.ModeSetuid != 0 {
		mode |= syscall.S_ISUID
	}
	if m&fs.ModeSetgid != 0 {
		mode |= syscall.S_ISGID
	}
	if m&fs.ModeSticky != 0 {
		mode |= syscall.S_ISVTX
	}
	return mode
}

func (r *Runtime) statResult(fi fs.FileInfo) (Value, error) {
	t, err := r.structSeqTypeEx("os", "stat_result", statSeq, statExtra())
	if err != nil {
		return Value{}, err
	}
	sys := hostos.SysOf(fi)
	mtime := fi.ModTime()
	ns := func(t time.Time) (Value, error) {
		if t.IsZero() {
			return Int(0), nil
		}
		return r.newBigInt64(t.UnixNano())
	}
	sec := func(t time.Time) float64 {
		if t.IsZero() {
			return 0
		}
		return float64(t.UnixNano()) / 1e9
	}
	items := []Value{Int(int64(modeOf(fi, sys))), r.uintValue(sys.Ino), r.uintValue(sys.Dev), Int(int64(sys.Nlink)),
		Int(int64(sys.Uid)), Int(int64(sys.Gid)), Int(fi.Size()), Int(sys.Atime.Unix()), Int(mtime.Unix()), Int(sys.Ctime.Unix()),
		Float(sec(sys.Atime)), Float(sec(mtime)), Float(sec(sys.Ctime))}
	for _, tm := range []time.Time{sys.Atime, mtime, sys.Ctime} {
		v, err := ns(tm)
		if err != nil {
			return Value{}, err
		}
		items = append(items, v)
	}
	items = append(items, Int(sys.Blksize), Int(sys.Blocks), r.uintValue(sys.Rdev))
	if goruntime.GOOS == "darwin" {
		items = append(items, Int(int64(sys.Flags)), Int(int64(sys.Gen)), Float(sec(sys.Birthtime)))
	}
	r.hold(items...)
	return r.newStructSeq(t, items)
}

func (r *Runtime) uintValue(u uint64) Value {
	if u <= math.MaxInt64 && model.IsSmall(int64(u)) {
		return Int(int64(u))
	}
	v, err := r.newBig(new(big.Int).SetUint64(u))
	if err != nil {
		return Int(0)
	}
	return v
}

// newUint64 is an int for u: small when it fits, else big.
func (r *Runtime) newUint64(u uint64) (Value, error) {
	if u <= model.MaxSmall {
		return Int(int64(u)), nil
	}
	return r.newBig(new(big.Int).SetUint64(u))
}

func (r *Runtime) newBigInt64(n int64) (Value, error) {
	if model.IsSmall(n) {
		return Int(n), nil
	}
	return r.newBig(big.NewInt(n))
}

// statPath is os.stat or os.lstat of a path.
func (r *Runtime) statPath(p string, follow bool) (fs.FileInfo, error) {
	h := r.hostOS()
	if !follow {
		if l, ok := h.FS.(hostos.Lstater); ok {
			return l.Lstat(r.resolve(p))
		}
	}
	return h.FS.Stat(r.resolve(p))
}

// fdStat is fstat(2) of program descriptor fd.
func (r *Runtime) fdStat(fd int) (fs.FileInfo, error) {
	d, ok := r.fdTable()[fd]
	if !ok {
		return nil, syscall.EBADF
	}
	if d.f != nil {
		return d.f.Stat()
	}
	if f, ok := r.stdStream(d.std).(*os.File); ok {
		return f.Stat()
	}
	return streamInfo{}, nil
}

func kwOr(kw map[string]Value, args []Value, i int, name string, dflt Value) Value {
	if i < len(args) {
		return args[i]
	}
	if v, ok := kw[name]; ok {
		return v
	}
	return dflt
}

func (r *Runtime) intArgOf(v Value, fn string) (int64, error) {
	if !isIntLike(v) {
		if _, err := r.getAttr(r.classOf(v), "__index__"); err != nil {
			if b, ok := r.baseOf(v); !ok || !isIntLike(b) {
				return 0, raise("TypeError", "%s(): an integer is required (got type %s)", fn, r.typeName(v))
			}
		}
		i, err := r.indexValue(v)
		if err != nil {
			return 0, err
		}
		v = i
	}
	b := r.bigOf(v)
	if !b.IsInt64() {
		return 0, raise("OverflowError", "Python int too large to convert to C int")
	}
	return b.Int64(), nil
}

// posixKw registers a posix function taking keywords.
func posixKw(name string, names []string, fn func(r *Runtime, args []Value, kw map[string]Value) (Value, error)) {
	modKw("posix", name, names, fn)
}

// posixClinic registers a posix function that parses its own keywords (Argument Clinic).
func posixClinic(name string, fn func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error)) {
	id := modFn("posix", name, func(r *Runtime, args []Value) (Value, error) { return fn(r, args, nil, nil) })
	builtins[id].kw = fn
}

func posixFn(name string, lo, hi int, fn func(r *Runtime, args []Value) (Value, error)) {
	modFn("posix", name, func(r *Runtime, args []Value) (Value, error) {
		if err := arity(name, args, lo, hi); err != nil {
			return Value{}, err
		}
		return fn(r, args)
	})
}

func posixModule() {
	for _, name := range []string{"stat", "lstat"} {
		posixKw(name, []string{"path", "dir_fd", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			p := newPathT(name, "path", false, name == "stat")
			if err := r.convertPath(p, kwOr(kw, args, 0, "path", Value{})); err != nil {
				return Value{}, err
			}
			dirFd, err := r.dirFd(kw["dir_fd"], have("HAVE_FSTATAT"))
			if err != nil {
				return Value{}, err
			}
			follow := false
			if name == "stat" {
				if follow, err = r.followSymlinks(kw["follow_symlinks"]); err != nil {
					return Value{}, err
				}
			}
			// posix_do_stat, which names stat for lstat too.
			if err := pathDirFdInvalid("stat", p, dirFd); err != nil {
				return Value{}, err
			}
			if err := dirFdFdInvalid("stat", dirFd, p.fd); err != nil {
				return Value{}, err
			}
			if err := fdFollowInvalid("stat", p.fd, follow); err != nil {
				return Value{}, err
			}
			var fi fs.FileInfo
			switch {
			case p.fd != -1:
				fi, err = r.fdStat(p.fd)
			case !p.given:
				// The descriptor -1 is path_t's "none", so this is stat(NULL).
				err = syscall.EFAULT
			default:
				var host string
				if host, err = r.at(p, dirFd); err == nil {
					fi, err = r.statPath(host, follow)
				}
			}
			if err != nil {
				return Value{}, r.osErr(err, p.obj)
			}
			return r.statResult(fi)
		})
	}
	posixFn("fstat", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		fi, err := r.fdStat(fd)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.statResult(fi)
	})
	posixFn("getcwd", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		wd, err := r.cwdPath()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newStr(r.fsDecode(wd))
	})
	posixFn("getcwdb", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		wd, err := r.cwdPath()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newBytes(wd)
	})
	posixFn("chdir", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		p := newPathT("chdir", "path", false, chdirTakesFd)
		if err := r.convertPath(p, args[0]); err != nil {
			return Value{}, err
		}
		if err := r.audit("os.chdir", []Value{p.obj}); err != nil {
			return Value{}, err
		}
		if p.fd != -1 {
			return None, r.fdChdir(p.fd, p.obj)
		}
		target, err := r.physical(r.resolve(p.narrow))
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		fi, err := r.hostOS().FS.Stat(target)
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		if !fi.IsDir() {
			return Value{}, r.osErr(syscall.ENOTDIR, p.obj)
		}
		r.cwd = target
		return None, nil
	})
	posixFn("umask", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		m, err := r.intArgOf(args[0], "umask")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(r.hostOS().Proc.Umask(int(m)))), nil
	})
	posixFn("fsync", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Value{}, err
		}
		if d.f != nil {
			if err := d.f.Sync(); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		return None, nil
	})
	posixFn("close", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		n, err := r.intArgOf(args[0], "close")
		if err != nil {
			return Value{}, err
		}
		if err := r.closeFD(int(n)); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	posixFn("closerange", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		lo, err := r.intArgOf(args[0], "closerange")
		if err != nil {
			return Value{}, err
		}
		hi, err := r.intArgOf(args[1], "closerange")
		if err != nil {
			return Value{}, err
		}
		for n := range r.fdTable() {
			if int64(n) >= lo && int64(n) < hi {
				r.closeFD(n)
			}
		}
		return None, nil
	})
	posixFn("read", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Value{}, err
		}
		n, err := r.intArgOf(args[1], "read")
		if err != nil {
			return Value{}, err
		}
		if n < 0 {
			return Value{}, raise("ValueError", "negative count")
		}
		if n > int64(r.opts.MemCap) {
			return Value{}, raise("MemoryError", "")
		}
		var src io.Reader = d.f
		if d.f == nil {
			s, _ := r.stdStream(d.std).(io.Reader)
			if s == nil {
				return r.newBytes("")
			}
			src = s
		}
		buf := make([]byte, n)
		k, err := r.fdIO(d, false, func(int) (int, error) { return src.Read(buf) })
		if err == syscall.EAGAIN {
			return Value{}, r.osErr(err)
		}
		if err != nil && err != io.EOF {
			return Value{}, err
		}
		return r.newBytes(string(buf[:k]))
	})
	posixFn("write", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Value{}, err
		}
		data, err := r.bytesArg(args[1])
		if err != nil {
			return Value{}, err
		}
		var dst io.Writer = d.f
		if d.f == nil {
			w, _ := r.stdStream(d.std).(io.Writer)
			if w == nil {
				return Int(int64(len(data))), nil
			}
			dst = w
		}
		k, err := r.writeAll(d, []byte(data), dst.Write)
		if err == syscall.EAGAIN {
			return Value{}, r.osErr(err)
		}
		if err != nil {
			return Value{}, err
		}
		return Int(int64(k)), nil
	})
	posixFn("lseek", 3, 3, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Value{}, err
		}
		pos, err := r.intArgOf(args[1], "lseek")
		if err != nil {
			return Value{}, err
		}
		how, err := r.intArgOf(args[2], "lseek")
		if err != nil {
			return Value{}, err
		}
		if d.f == nil {
			return Value{}, r.osErr(syscall.ESPIPE)
		}
		n, err := d.f.Seek(pos, int(how))
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(n), nil
	})
	posixFn("pread", 3, 3, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Value{}, err
		}
		n, err := r.intArgOf(args[1], "pread")
		if err != nil {
			return Value{}, err
		}
		off, err := r.intArgOf(args[2], "pread")
		if err != nil {
			return Value{}, err
		}
		if d.f == nil {
			return Value{}, r.osErr(syscall.ESPIPE)
		}
		buf := make([]byte, n)
		k, err := d.f.ReadAt(buf, off)
		if err != nil && err != io.EOF {
			return Value{}, r.osErr(err)
		}
		return r.newBytes(string(buf[:k]))
	})
	posixFn("pwrite", 3, 3, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Value{}, err
		}
		data, err := r.bytesArg(args[1])
		if err != nil {
			return Value{}, err
		}
		off, err := r.intArgOf(args[2], "pwrite")
		if err != nil {
			return Value{}, err
		}
		if d.f == nil {
			return Value{}, r.osErr(syscall.ESPIPE)
		}
		k, err := d.f.WriteAt([]byte(data), off)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(int64(k)), nil
	})
	posixFn("isatty", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Bool(false), nil
		}
		tty, _, _ := r.terminal(d)
		return Bool(tty), nil
	})
	posixFn("device_encoding", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		if d, _, err := r.fdOf(args[0]); err == nil {
			if tty, _, _ := r.terminal(d); tty {
				return r.newStr("utf-8")
			}
		}
		return None, nil
	})
	posixFn("get_terminal_size", 0, 1, func(r *Runtime, args []Value) (Value, error) {
		fdv := Int(1)
		if len(args) == 1 {
			fdv = args[0]
		}
		d, _, err := r.fdOf(fdv)
		if err != nil {
			return Value{}, err
		}
		tty, cols, lines := r.terminal(d)
		if !tty {
			return Value{}, r.osErr(syscall.ENOTTY)
		}
		t, err := r.structSeqType("os", "terminal_size", []string{"columns", "lines"})
		if err != nil {
			return Value{}, err
		}
		return r.newStructSeq(t, []Value{Int(int64(cols)), Int(int64(lines))})
	})
	posixFn("pipe", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		rd, wr, err := r.hostPipe(0)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		a, b := 1, 1
		x := r.newFD(&pyFD{f: rd, std: -1, refs: &a})
		y := r.newFD(&pyFD{f: wr, std: -1, refs: &b})
		return r.newTuple([]Value{Int(int64(x)), Int(int64(y))})
	})
	posixFn("dup", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		d, _, err := r.fdOf(args[0])
		if err != nil {
			return Value{}, err
		}
		*d.refs++
		c := *d
		c.inheritable = false
		return Int(int64(r.newFD(&c))), nil
	})
	posixKw("dup2", []string{"fd", "fd2", "inheritable"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		d, _, err := r.fdOf(kwOr(kw, args, 0, "fd", Value{}))
		if err != nil {
			return Value{}, err
		}
		n2, err := r.intArgOf(kwOr(kw, args, 1, "fd2", Value{}), "dup2")
		if err != nil {
			return Value{}, err
		}
		if n2 < 0 {
			return Value{}, r.osErr(syscall.EBADF)
		}
		inh, err := r.truth(kwOr(kw, args, 2, "inheritable", Bool(true)))
		if err != nil {
			return Value{}, err
		}
		if old, ok := r.fdTable()[int(n2)]; ok && old != d {
			r.closeFD(int(n2))
		}
		*d.refs++
		c := *d
		c.inheritable = inh
		r.fdTable()[int(n2)] = &c
		return Int(n2), nil
	})
	for _, name := range []string{"get_inheritable", "get_blocking"} {
		posixFn(name, 1, 1, func(r *Runtime, args []Value) (Value, error) {
			d, _, err := r.fdOf(args[0])
			if err != nil {
				return Value{}, err
			}
			if name == "get_inheritable" {
				return Bool(d.inheritable), nil
			}
			return Bool(d.blocking()), nil
		})
	}
	for _, name := range []string{"set_inheritable", "set_blocking"} {
		posixFn(name, 2, 2, func(r *Runtime, args []Value) (Value, error) {
			d, _, err := r.fdOf(args[0])
			if err != nil {
				return Value{}, err
			}
			t, err := r.truth(args[1])
			if err != nil {
				return Value{}, err
			}
			if name == "set_inheritable" {
				d.inheritable = t
			} else {
				*d.nonblock = !t
			}
			return None, nil
		})
	}
	posixFn("putenv", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		k, _, err := r.fsPath(args[0], "putenv")
		if err != nil {
			return Value{}, err
		}
		v, _, err := r.fsPath(args[1], "putenv")
		if err != nil {
			return Value{}, err
		}
		if k == "" || strings.Contains(k, "=") {
			return Value{}, raise("ValueError", "illegal environment variable name")
		}
		if err := r.hostOS().Env.Setenv(k, v); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	posixFn("unsetenv", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		k, _, err := r.fsPath(args[0], "unsetenv")
		if err != nil {
			return Value{}, err
		}
		if k == "" || strings.Contains(k, "=") {
			return Value{}, raise("ValueError", "illegal environment variable name")
		}
		if err := r.hostOS().Env.Unsetenv(k); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	for name, f := range map[string]func(hostos.Process) int{"getpid": hostos.Process.Getpid, "getppid": hostos.Process.Getppid,
		"getuid": hostos.Process.Getuid, "geteuid": hostos.Process.Geteuid, "getgid": hostos.Process.Getgid, "getegid": hostos.Process.Getegid} {
		posixFn(name, 0, 0, func(r *Runtime, args []Value) (Value, error) { return Int(int64(f(r.hostOS().Proc))), nil })
	}
	posixFn("getlogin", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		for _, kv := range r.hostOS().Env.Environ() {
			if k, v, ok := strings.Cut(kv, "="); ok && (k == "LOGNAME" || k == "USER") && v != "" {
				return r.newStr(v)
			}
		}
		return Value{}, r.osErr(syscall.ENXIO)
	})
	posixFn("uname", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		t, err := r.unameResult()
		if err != nil {
			return Value{}, err
		}
		u := r.hostOS().Proc.Uname()
		items := make([]Value, 5)
		for i, s := range u {
			if items[i], err = r.newStr(s); err != nil {
				return Value{}, err
			}
		}
		r.hold(items...)
		return r.newStructSeq(t, items)
	})
	posixFn("cpu_count", 0, 0, func(r *Runtime, args []Value) (Value, error) { return r.cpuCount() })
	posixFn("urandom", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		n, err := r.intArgOf(args[0], "urandom")
		if err != nil {
			return Value{}, err
		}
		if n < 0 {
			return Value{}, raise("ValueError", "negative argument not allowed")
		}
		if n > int64(r.opts.MemCap) {
			return Value{}, raise("MemoryError", "")
		}
		e, ok := r.hostOS().Proc.(hostos.Entropy)
		if !ok {
			return Value{}, r.osErr(syscall.ENOSYS)
		}
		b := make([]byte, n)
		if err := e.ReadEntropy(b); err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newBytes(string(b))
	})
	posixFn("strerror", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		n, err := r.intArgOf(args[0], "strerror")
		if err != nil {
			return Value{}, err
		}
		return r.newStr(strerror(syscall.Errno(n)))
	})
	posixFn("fspath", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		v := args[0]
		if u := r.unwrap(v); u[0] == value.KindString || u[0] == model.KBytes {
			return v, nil
		}
		f, ok := r.specialAny(v, "__fspath__")
		if !ok {
			return Value{}, raise("TypeError", "expected str, bytes or os.PathLike object, not %s", r.typeName(v))
		}
		p, err := r.callSpecial(f, v)
		if err != nil {
			return Value{}, err
		}
		if u := r.unwrap(p); u[0] != value.KindString && u[0] != model.KBytes {
			return Value{}, raise("TypeError", "expected %s.__fspath__() to return str or bytes, not %s", r.typeName(v), r.typeName(p))
		}
		return p, nil
	})
	posixFn("_exit", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		n, err := r.intArgOf(args[0], "_exit")
		if err != nil {
			return Value{}, err
		}
		return Value{}, &exitError{int(n)}
	})
	spec("posix").consts = func(r *Runtime) ([]moduleConst, error) {
		out := []moduleConst{{"error", typeValue(typeIDs["OSError"])}}
		env, err := r.newDict()
		if err != nil {
			return nil, err
		}
		for _, kv := range r.hostOS().Env.Environ() {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || k == "" {
				continue
			}
			kb, err := r.newBytes(k)
			if err != nil {
				return nil, err
			}
			vb, err := r.newBytes(v)
			if err != nil {
				return nil, err
			}
			if err := r.dictSet(mem.Ref(env[1]), kb, vb); err != nil {
				return nil, err
			}
		}
		labels := make([]Value, len(haveFunctions))
		for i, n := range haveFunctions {
			v, err := r.newStr(n)
			if err != nil {
				return nil, err
			}
			labels[i] = r.held(v)
		}
		have, err := r.newList(labels)
		if err != nil {
			return nil, err
		}
		out = append(out, moduleConst{"environ", env}, moduleConst{"_have_functions", have})
		for k, v := range posixConsts {
			out = append(out, moduleConst{k, Int(v)})
		}
		names, err := r.posixNamesConsts()
		if err != nil {
			return nil, err
		}
		out = append(out, names...)
		for _, name := range []string{"stat_result", "terminal_size", "statvfs_result", "uname_result", "times_result"} {
			var t Value
			switch name {
			case "stat_result":
				t, err = r.structSeqTypeEx("os", "stat_result", statSeq, statExtra())
			case "terminal_size":
				t, err = r.structSeqType("os", "terminal_size", []string{"columns", "lines"})
			case "statvfs_result":
				t, err = r.statvfsResult()
			case "times_result":
				t, err = r.timesResult()
			default:
				t, err = r.unameResult()
			}
			if err != nil {
				return nil, err
			}
			out = append(out, moduleConst{name, t})
		}
		dirEntry, err := r.posixClass("DirEntry")
		if err != nil {
			return nil, err
		}
		return append(out, moduleConst{"DirEntry", dirEntry}), nil
	}
}

func (r *Runtime) statvfsResult() (Value, error) {
	return r.structSeqTypeEx("os", "statvfs_result", []string{"f_bsize", "f_frsize", "f_blocks", "f_bfree",
		"f_bavail", "f_files", "f_ffree", "f_favail", "f_flag", "f_namemax"}, []string{"f_fsid"})
}

func (r *Runtime) timesResult() (Value, error) {
	return r.structSeqType("posix", "times_result", []string{"user", "system", "children_user", "children_system", "elapsed"})
}

func (r *Runtime) unameResult() (Value, error) {
	return r.structSeqType("posix", "uname_result", []string{"sysname", "nodename", "release", "version", "machine"})
}

// physical is the absolute path p with every symbolic link in it resolved through the host's file
// system, as getcwd(3) names the directory chdir enters; a file system without links has p cleaned.
func (r *Runtime) physical(p string) (string, error) {
	sl, ok := r.hostOS().FS.(hostos.Symlinker)
	if !ok {
		return filepath.Clean(p), nil
	}
	sep := string(filepath.Separator)
	vol := filepath.VolumeName(p)
	out := vol + sep
	parts := strings.Split(p[len(vol):], sep)
	for links, i := 0, 0; i < len(parts); i++ {
		switch part := parts[i]; part {
		case "", ".":
		case "..":
			out = filepath.Dir(out)
		default:
			next := filepath.Join(out, part)
			fi, err := sl.Lstat(next)
			if err != nil {
				return "", err
			}
			if fi.Mode()&fs.ModeSymlink == 0 {
				out = next
				continue
			}
			if links++; links > 40 {
				return "", syscall.ELOOP
			}
			t, err := sl.Readlink(next)
			if err != nil {
				return "", err
			}
			if filepath.IsAbs(t) {
				vol = filepath.VolumeName(t)
				out, t = vol+sep, t[len(vol):]
			}
			parts, i = append(strings.Split(t, sep), parts[i+1:]...), -1
		}
	}
	return out, nil
}

// goMode is a POSIX mode as Go's: permissions and the setuid, setgid and sticky bits.
func goMode(m uint32) fs.FileMode {
	mode := fs.FileMode(m & 0o777)
	if m&syscall.S_ISUID != 0 {
		mode |= fs.ModeSetuid
	}
	if m&syscall.S_ISGID != 0 {
		mode |= fs.ModeSetgid
	}
	if m&syscall.S_ISVTX != 0 {
		mode |= fs.ModeSticky
	}
	return mode
}

// readDir reads directory p's entries as readdir(3) gives them, opened as opendir(3) opens it
// (openDirFlags): what is not a directory, a FIFO among them, fails at once instead of blocking the open.
func (r *Runtime) readDir(p string) ([]hostos.Dirent, error) {
	f, err := r.hostOS().FS.OpenFile(r.resolve(p), os.O_RDONLY|openDirFlags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return hostos.ReadDirents(f)
}

// terminal is isatty and the window size of a descriptor.
func (r *Runtime) terminal(d *pyFD) (bool, int, int) {
	if d.f != nil {
		return hostos.Terminal(d.f)
	}
	return hostos.Terminal(r.stdStream(d.std))
}

// streamInfo is the FileInfo of a program stream that is not a host file: a character device.
type streamInfo struct{}

func (streamInfo) Name() string       { return "" }
func (streamInfo) Size() int64        { return 0 }
func (streamInfo) Mode() fs.FileMode  { return fs.ModeCharDevice | fs.ModeDevice | 0o620 }
func (streamInfo) ModTime() time.Time { return time.Time{} }
func (streamInfo) IsDir() bool        { return false }
func (streamInfo) Sys() any           { return nil }

func moduleFn(mod, name string) int {
	for _, f := range spec(mod).funcs {
		if f.name == name {
			return f.id
		}
	}
	panic("no " + mod + "." + name)
}

func init() { posixModule() }
