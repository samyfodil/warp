package runtime

import (
	"errors"
	"io"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// _io.FileIO, as Modules/_io/fileio.c: raw, unbuffered I/O on a descriptor of the run's table
// (posix.go), opened from a path, a descriptor or an opener.

// FileIO's state fields.
const (
	fioFD         = iota // the descriptor, -1 once closed
	fioReadable          // 1 when opened for reading
	fioWritable          // 1 when opened for writing
	fioAppending         // 1 for mode 'a'
	fioCreated           // 1 for mode 'x'
	fioCloseFD           // 1 when close() closes the descriptor
	fioSeekable          // -1 until asked, then 0 or 1
	fioBlksize           // the descriptor's block size
	fioFinalizing        // 1 while the finalizer closes it
)

func (r *Runtime) fileIOState(self Value, method string, needOpen bool) (mem.Ref, error) {
	st, err := r.ioState(self, ioFile, method)
	if err != nil {
		return 0, err
	}
	if needOpen && r.ioInt(st, fioFD) < 0 {
		return 0, raise("ValueError", "I/O operation on closed file")
	}
	return st, nil
}

// fioDesc is an open FileIO's descriptor entry.
func (r *Runtime) fioDesc(st mem.Ref) (*pyFD, error) {
	d, ok := r.fdTable()[r.ioInt(st, fioFD)]
	if !ok {
		return nil, r.osErr(syscall.EBADF)
	}
	return d, nil
}

// fdReader and fdWriter are what a descriptor reads from and writes to.
func (r *Runtime) fdReader(d *pyFD) io.Reader {
	if d.f != nil {
		return d.f
	}
	if s, ok := r.stdStream(d.std).(io.Reader); ok {
		return s
	}
	return strings.NewReader("")
}

func (r *Runtime) fdWriter(d *pyFD) io.Writer {
	if d.f != nil {
		return d.f
	}
	if w, ok := r.stdStream(d.std).(io.Writer); ok {
		return w
	}
	return io.Discard
}

// fdReadN reads at most n bytes, one read(2); syscall.EAGAIN itself when d is non-blocking and has
// nothing, which FileIO answers with None.
func (r *Runtime) fdReadN(d *pyFD, n int) ([]byte, error) {
	if n > r.opts.MemCap {
		return nil, raise("MemoryError", "")
	}
	buf := make([]byte, n)
	k, err := r.fdRead(d, r.fdReader(d), buf)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return buf[:k], nil
}

// fdWrite writes data to d, as one write(2); syscall.EAGAIN itself when d is non-blocking and full.
func (r *Runtime) fdWrite(d *pyFD, data []byte) (int, error) {
	return r.fdWriteWith(d, data, r.fdWriter(d).Write)
}

// writeAll is write(2) of data to d: on a blocking descriptor the chunks fdIO cuts it into until all
// is written, or until a signal is pending once some is, the partial count an interrupted write
// returns; on a non-blocking one a single attempt. A write failing after some data gives that count,
// as the system call does; a signal handler's exception raised while waiting propagates, the count
// lost as in CPython.
func (r *Runtime) writeAll(d *pyFD, data []byte, write func([]byte) (int, error)) (int, error) {
	total := 0
	for {
		var werr error
		k, err := r.fdIO(d, true, func(limit int) (int, error) {
			rest := data[total:]
			if limit >= 0 && len(rest) > limit {
				rest = rest[:limit]
			}
			n, e := write(rest)
			werr = e
			return n, e
		})
		total += k
		switch {
		case err != nil && werr != nil && total > 0:
			return total, nil
		case err != nil:
			return 0, err
		case total >= len(data) || k == 0 || !d.blocking() || r.sigTripped.Load():
			return total, nil
		}
	}
}

func (r *Runtime) checkFioReadable(st mem.Ref) error {
	if r.ioInt(st, fioReadable) == 0 {
		return r.unsupported("File not open for reading")
	}
	return nil
}

func (r *Runtime) checkFioWritable(st mem.Ref) error {
	if r.ioInt(st, fioWritable) == 0 {
		return r.unsupported("File not open for writing")
	}
	return nil
}

// fioMode is FileIO.mode: the mode letters it was opened with.
func (r *Runtime) fioMode(st mem.Ref) string {
	switch {
	case r.ioInt(st, fioCreated) != 0:
		if r.ioInt(st, fioReadable) != 0 {
			return "xb+"
		}
		return "xb"
	case r.ioInt(st, fioAppending) != 0:
		if r.ioInt(st, fioReadable) != 0 {
			return "ab+"
		}
		return "ab"
	case r.ioInt(st, fioReadable) != 0:
		if r.ioInt(st, fioWritable) != 0 {
			return "rb+"
		}
		return "rb"
	}
	return "wb"
}

// fioReadAll is FileIO.readall: until end of file.
func (r *Runtime) fioReadAll(d *pyFD) ([]byte, error) {
	var out []byte
	chunk := ioDefaultBufferSize
	if d.f != nil {
		if fi, err := d.f.Stat(); err == nil && fi.Mode().IsRegular() {
			if pos, err := r.fdSeek(d, 0, io.SeekCurrent); err == nil && fi.Size() > pos {
				chunk = int(fi.Size()-pos) + 1
			}
		}
	}
	for {
		if len(out)+chunk > r.opts.MemCap {
			return nil, raise("MemoryError", "")
		}
		b, err := r.fdReadN(d, chunk)
		if err == syscall.EAGAIN && len(out) > 0 {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if len(b) == 0 {
			return out, nil
		}
		out = append(out, b...)
		chunk = max(chunk, len(out))
	}
}

// fileIOWrite is FileIO.write, the method BufferedWriter writes through without a bytes object
// (bufRawWrite).
var fileIOWrite Value

// fioWrite is FileIO.write(data) past its argument checks: the count written, None where the
// descriptor is non-blocking and full.
func (r *Runtime) fioWrite(st mem.Ref, data []byte) (Value, error) {
	d, err := r.fioDesc(st)
	if err != nil {
		return Value{}, err
	}
	k, err := r.fdWrite(d, data)
	if err == syscall.EAGAIN {
		return None, nil
	}
	if err != nil {
		return Value{}, err
	}
	return Int(int64(k)), nil
}

func lazyInit30() {
	ioNewDef("FileIO", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "FileIO.__new__(): not enough arguments")
		}
		return r.ioNew(args[0], ioFile, rawInt(-1), rawInt(0), rawInt(0), rawInt(0), rawInt(0), rawInt(1), rawInt(-1),
			rawInt(ioDefaultBufferSize), rawInt(0))
	})
	ioKw("FileIO", "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		names := []string{"file", "mode", "closefd", "opener"}
		vals := []Value{{}, {}, Bool(true), None}
		if len(args) > 5 {
			return Value{}, raise("TypeError", "FileIO() takes at most 4 arguments (%d given)", len(args)-1)
		}
		copy(vals, args[1:])
		for i, k := range kwn {
			j := indexOf(names, k)
			if j < 0 {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for FileIO()", k)
			}
			vals[j] = kwv[i]
		}
		if vals[0].Kind == model.KUnbound {
			return Value{}, raise("TypeError", "FileIO() missing required argument 'file' (pos 1)")
		}
		self := args[0]
		st, err := r.ioState(self, ioFile, "__init__")
		if err != nil {
			return Value{}, err
		}
		if fd := r.ioInt(st, fioFD); fd >= 0 && r.ioInt(st, fioCloseFD) != 0 {
			if err := r.closeFD(fd); err != nil {
				return Value{}, r.osErr(err)
			}
			r.ioSetInt(st, fioFD, -1)
		}
		file, mode := vals[0], "r"
		if vals[1].Kind != model.KUnbound {
			text, ok := r.strValue(vals[1])
			if !ok {
				return Value{}, raise("TypeError", "FileIO() argument 'mode' must be str, not %s", r.typeName(vals[1]))
			}
			mode = text
		}
		closefd, err := r.truth(vals[2])
		if err != nil {
			return Value{}, err
		}
		if file.Kind == model.KFloat {
			return Value{}, raise("TypeError", "integer argument expected, got float")
		}
		fd := -1
		if isIntLike(r.unwrap(file)) {
			n, _ := r.int64Of(r.unwrap(file))
			if n < 0 {
				return Value{}, raise("ValueError", "negative file descriptor")
			}
			fd = int(n)
		}
		readable, writable, appending, created, plus := false, false, false, false, false
		flags := 0
		rwa := false
		for _, c := range mode {
			switch c {
			case 'x', 'r', 'w', 'a':
				if rwa {
					return Value{}, raise("ValueError", "Must have exactly one of create/read/write/append mode and at most one plus")
				}
				rwa = true
				switch c {
				case 'x':
					created, writable = true, true
					flags |= r.oflag("O_EXCL") | r.oflag("O_CREAT")
				case 'r':
					readable = true
				case 'w':
					writable = true
					flags |= r.oflag("O_CREAT") | r.oflag("O_TRUNC")
				case 'a':
					writable, appending = true, true
					flags |= r.oflag("O_APPEND") | r.oflag("O_CREAT")
				}
			case 'b':
			case '+':
				if plus {
					return Value{}, raise("ValueError", "Must have exactly one of create/read/write/append mode and at most one plus")
				}
				readable, writable, plus = true, true, true
			default:
				return Value{}, raise("ValueError", "invalid mode: %s", mode)
			}
		}
		if !rwa {
			return Value{}, raise("ValueError", "Must have exactly one of create/read/write/append mode and at most one plus")
		}
		switch {
		case readable && writable:
			flags |= r.oflag("O_RDWR")
		case readable:
			flags |= r.oflag("O_RDONLY")
		default:
			flags |= r.oflag("O_WRONLY")
		}
		windows := r.platform() == "windows"
		if windows {
			flags |= r.oflag("O_BINARY") | r.oflag("O_NOINHERIT")
		} else {
			flags |= r.oflag("O_CLOEXEC")
		}
		ms, err := r.newStr(mode)
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("open", []Value{file, ms, Int(int64(flags))}); err != nil {
			return Value{}, err
		}
		var name Value
		fdIsOwn := false // opened here, rather than the caller's
		if fd >= 0 {
			if _, ok := r.fdTable()[fd]; !ok {
				return Value{}, r.osErr(syscall.EBADF)
			}
		} else {
			if !closefd {
				return Value{}, raise("ValueError", "Cannot use closefd=False with file name")
			}
			if opener := vals[3]; opener.Kind != model.KNone {
				got, err := r.call(opener, []Value{file, Int(int64(flags))})
				if err != nil {
					return Value{}, err
				}
				if !isIntLike(got) {
					return Value{}, raise("TypeError", "expected integer from opener")
				}
				n, _ := r.int64Of(got)
				if n < 0 {
					return Value{}, raise("ValueError", "opener returned %d", n)
				}
				fd, fdIsOwn = int(n), true
			} else {
				p, _, err := r.fsPath(file, "FileIO")
				if err != nil {
					return Value{}, err
				}
				if windows {
					d, err := r.crtOpen(r.resolve(p), flags, 0o666)
					if err != nil {
						return Value{}, r.osErrno(err, file)
					}
					fd = r.newFD(d)
				} else {
					f, err := r.hostOS().FS.OpenFile(r.resolve(p), flags&^r.oflag("O_CLOEXEC"), 0o666)
					if err != nil {
						return Value{}, r.osErr(err, file)
					}
					one := 1
					fd = r.newFD(&pyFD{f: f, std: -1, refs: &one})
				}
				fdIsOwn = true
			}
			name = file
		}
		r.ioSetInt(st, fioFD, fd)
		// A failure past here leaves the object owning no descriptor, as fileio_init's error path: one
		// it opened is closed, the caller's is the caller's (test_fileio's testUnclosedFDOnException).
		fail := func(err error) (Value, error) {
			if fdIsOwn {
				r.closeFD(fd)
			}
			r.ioSetInt(st, fioFD, -1)
			return Value{}, err
		}
		r.ioSetInt(st, fioReadable, b2i(readable))
		r.ioSetInt(st, fioWritable, b2i(writable))
		r.ioSetInt(st, fioAppending, b2i(appending))
		r.ioSetInt(st, fioCreated, b2i(created))
		r.ioSetInt(st, fioCloseFD, b2i(closefd))
		r.ioSetInt(st, fioSeekable, -1)
		d, err := r.fioDesc(st)
		if err != nil {
			return fail(err)
		}
		if d.f != nil {
			if fi, err := d.f.Stat(); err == nil {
				if fi.IsDir() {
					return fail(r.osErr(syscall.EISDIR, file))
				}
				if bs := hostos.SysOf(fi).Blksize; bs > 1 {
					r.ioSetInt(st, fioBlksize, int(bs))
				}
			}
		}
		// Windows: _setmode(fd, O_BINARY), so the C runtime translates no newlines.
		if windows {
			d.crtMode = 0
		}
		if name.Kind == 0 {
			name = file
		}
		if err := r.setAttr(self, "name", name); err != nil {
			return fail(err)
		}
		if appending && d.f != nil {
			if _, err := r.fdSeek(d, 0, io.SeekEnd); err != nil && !errors.Is(err, syscall.ESPIPE) {
				return fail(r.osErr(err))
			}
		}
		return None, nil
	})
	ioDef("FileIO", "read", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("read", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.fileIOState(args[0], "read", true)
		if err != nil {
			return Value{}, err
		}
		if err := r.checkFioReadable(st); err != nil {
			return Value{}, err
		}
		n, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		var b []byte
		if n < 0 {
			b, err = r.fioReadAll(d)
		} else {
			b, err = r.fdReadN(d, n)
		}
		if err == syscall.EAGAIN {
			return None, nil
		}
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(b))
	})
	ioDef("FileIO", "readall", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.fileIOState(args[0], "readall", true)
		if err != nil {
			return Value{}, err
		}
		if err := r.checkFioReadable(st); err != nil {
			return Value{}, err
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		b, err := r.fioReadAll(d)
		if err == syscall.EAGAIN {
			return None, nil
		}
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(b))
	})
	ioDef("FileIO", "readinto", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readinto", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, err := r.fileIOState(args[0], "readinto", true)
		if err != nil {
			return Value{}, err
		}
		if err := r.checkFioReadable(st); err != nil {
			return Value{}, err
		}
		n, err := r.length(args[1])
		if err != nil {
			return Value{}, err
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		b, err := r.fdReadN(d, n)
		if err == syscall.EAGAIN {
			return None, nil
		}
		if err != nil {
			return Value{}, err
		}
		k, err := r.writeInto(args[1], b)
		return Int(int64(k)), err
	})
	ioDef("FileIO", "write", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("write", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, err := r.fileIOState(args[0], "write", true)
		if err != nil {
			return Value{}, err
		}
		if err := r.checkFioWritable(st); err != nil {
			return Value{}, err
		}
		data, err := r.ioBuffer(args[1], "")
		if err != nil {
			return Value{}, err
		}
		return r.fioWrite(st, data)
	})
	fileIOWrite = Value{Kind: model.KBuiltin, Payload: uint64(ioMembers["FileIO"][len(ioMembers["FileIO"])-1].id)}
	ioDef("FileIO", "seek", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("seek", args, 2, 3); err != nil {
			return Value{}, err
		}
		st, err := r.fileIOState(args[0], "seek", true)
		if err != nil {
			return Value{}, err
		}
		if args[1].Kind == model.KFloat {
			return Value{}, raise("TypeError", "an integer is required")
		}
		pos, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		whence := 0
		if len(args) == 3 {
			if whence, err = r.sizeArg(args, 2); err != nil {
				return Value{}, err
			}
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		if d.f == nil {
			return Value{}, r.osErr(syscall.ESPIPE)
		}
		n, err := r.fdSeek(d, int64(pos), whence)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(n), nil
	})
	ioDef("FileIO", "tell", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.fileIOState(args[0], "tell", true)
		if err != nil {
			return Value{}, err
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		if d.f == nil {
			return Value{}, r.osErr(syscall.ESPIPE)
		}
		n, err := r.fdSeek(d, 0, io.SeekCurrent)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(n), nil
	})
	ioDef("FileIO", "truncate", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("truncate", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.fileIOState(args[0], "truncate", true)
		if err != nil {
			return Value{}, err
		}
		if err := r.checkFioWritable(st); err != nil {
			return Value{}, err
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		if d.f == nil {
			return Value{}, r.osErr(syscall.EINVAL)
		}
		var size int64
		if len(args) == 2 && args[1].Kind != model.KNone {
			n, err := r.sizeArg(args, 1)
			if err != nil {
				return Value{}, err
			}
			size = int64(n)
		} else if size, err = d.f.Seek(0, io.SeekCurrent); err != nil {
			return Value{}, r.osErr(err)
		}
		if err := d.f.Truncate(size); err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(size), nil
	})
	ioDef("FileIO", "close", func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		st, err := r.ioState(self, ioFile, "close")
		if err != nil {
			return Value{}, err
		}
		base, err := r.ioClass("_RawIOBase")
		if err != nil {
			return Value{}, err
		}
		closeFn, _ := r.lookup(base, "close")
		_, cerr := r.call(closeFn, []Value{self})
		// The resource warning runs Python (the file's repr, the warnings module), where flush's
		// exception, which nothing counts until a handler binds it, must stay alive.
		pe := r.fly(cerr)
		defer r.landed(pe)
		if fd := r.ioInt(st, fioFD); fd >= 0 {
			if r.ioInt(st, fioCloseFD) != 0 {
				if r.ioInt(st, fioFinalizing) != 0 {
					r.resourceWarning(self)
				}
				if err := r.closeFD(fd); err != nil && cerr == nil {
					cerr = r.osErr(err)
				}
			}
			r.ioSetInt(st, fioFD, -1)
		}
		return None, cerr
	})
	ioDef("FileIO", "seekable", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.fileIOState(args[0], "seekable", true)
		if err != nil {
			return Value{}, err
		}
		if s := r.ioInt(st, fioSeekable); s >= 0 {
			return Bool(s == 1), nil
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		ok := false
		if d.f != nil {
			_, serr := d.f.Seek(0, io.SeekCurrent)
			ok = serr == nil
		}
		r.ioSetInt(st, fioSeekable, b2i(ok))
		return Bool(ok), nil
	})
	ioDef("FileIO", "readable", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.fileIOState(args[0], "readable", true)
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, fioReadable) != 0), nil
	})
	ioDef("FileIO", "writable", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.fileIOState(args[0], "writable", true)
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, fioWritable) != 0), nil
	})
	ioDef("FileIO", "fileno", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.fileIOState(args[0], "fileno", true)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(r.ioInt(st, fioFD))), nil
	})
	ioDef("FileIO", "isatty", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.fileIOState(args[0], "isatty", true)
		if err != nil {
			return Value{}, err
		}
		d, err := r.fioDesc(st)
		if err != nil {
			return Value{}, err
		}
		tty, _, _ := r.terminal(d)
		return Bool(tty), nil
	})
	ioDef("FileIO", "_dealloc_warn", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_dealloc_warn", args, 2, 2); err != nil {
			return Value{}, err
		}
		st, err := r.ioState(args[0], ioFile, "_dealloc_warn")
		if err != nil {
			return Value{}, err
		}
		if r.ioInt(st, fioFD) >= 0 && r.ioInt(st, fioCloseFD) != 0 {
			r.resourceWarning(args[1])
		}
		return None, nil
	})
	ioDef("FileIO", "__getstate__", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("TypeError", "cannot pickle '%s' instances", r.typeName(args[0]))
	})
	ioDef("FileIO", "__repr__", func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		st, err := r.ioState(self, ioFile, "__repr__")
		if err != nil {
			return Value{}, err
		}
		tn := r.qualName(r.classOf(self))
		if r.ioInt(st, fioFD) < 0 {
			return r.newStr("<" + tn + " [closed]>")
		}
		closefd := "False"
		if r.ioInt(st, fioCloseFD) != 0 {
			closefd = "True"
		}
		mv, err := r.newStr(r.fioMode(st))
		if err != nil {
			return Value{}, err
		}
		mode := r.repr(mv)
		name, err := r.getAttr(self, "name")
		if err != nil {
			if !r.errIs(err, "AttributeError") {
				return Value{}, err
			}
			return r.newStr("<" + tn + " fd=" + itoa(r.ioInt(st, fioFD)) + " mode=" + mode + " closefd=" + closefd + ">")
		}
		ns, err := r.reprGuarded(self, name)
		if err != nil {
			return Value{}, err
		}
		return r.newStr("<" + tn + " name=" + ns + " mode=" + mode + " closefd=" + closefd + ">")
	})
	ioProp("FileIO", "closed", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioFile, "closed")
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, fioFD) < 0), nil
	})
	ioProp("FileIO", "closefd", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioFile, "closefd")
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, fioCloseFD) != 0), nil
	})
	ioProp("FileIO", "mode", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioFile, "mode")
		if err != nil {
			return Value{}, err
		}
		return r.newStr(r.fioMode(st))
	})
	ioMemberSet("FileIO", "_blksize", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioFile, "_blksize")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(r.ioInt(st, fioBlksize))), nil
	}, func(r *Runtime, self, v Value) error {
		st, err := r.ioState(self, ioFile, "_blksize")
		if err != nil {
			return err
		}
		// A T_INT member takes an int that fits a C int.
		if !isIntLike(r.unwrap(v)) {
			return raise("TypeError", "attribute value type must be int")
		}
		n, err := r.cIntArg(v)
		if err != nil {
			return err
		}
		r.ioSetInt(st, fioBlksize, n)
		return nil
	})
	ioMemberSet("FileIO", "_finalizing", func(r *Runtime, self Value) (Value, error) {
		st, err := r.ioState(self, ioFile, "_finalizing")
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, fioFinalizing) != 0), nil
	}, func(r *Runtime, self, v Value) error {
		st, err := r.ioState(self, ioFile, "_finalizing")
		if err != nil {
			return err
		}
		if v.Kind != model.KBool {
			return raise("TypeError", "attribute value type must be bool")
		}
		r.ioSetInt(st, fioFinalizing, b2i(v == Bool(true)))
		return nil
	})
}

// reprGuarded is repr(v) for the repr of self, which a recursive repr would loop through.
func (r *Runtime) reprGuarded(self, v Value) (string, error) {
	if r.reprActive == nil {
		r.reprActive = map[Value]bool{}
	}
	if r.reprActive[self] {
		return "", raise("RuntimeError", "reentrant call inside %s.__repr__", r.qualName(r.classOf(self)))
	}
	r.reprActive[self] = true
	defer delete(r.reprActive, self)
	return r.toRepr(v)
}

// resourceWarning warns that source was finalized without being closed: ResourceWarning
// "unclosed file", as fileio_dealloc_warn issues it.
func (r *Runtime) resourceWarning(source Value) {
	s, err := r.toRepr(source)
	if err != nil {
		return
	}
	if err := r.warnSource("ResourceWarning", "unclosed file "+s, source); err != nil {
		r.unraisable(source, err)
	}
}

// warnSource is PyErr_WarnExplicitObject's source form: warnings.warn(msg, category, 1, source).
func (r *Runtime) warnSource(category, msg string, source Value) error {
	return r.warnGo(category, msg, source)
}

// oflag is the platform's open flag of the name (os.O_*), 0 where it has none.
func (r *Runtime) oflag(name string) int {
	if r.platform() == "windows" {
		return int(ntConsts[name])
	}
	return int(posixConsts[name])
}

func init() { lazyInits = append(lazyInits, lazyInit30) }
