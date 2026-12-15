package fs

import (
	"math"
	"os"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
)

// fs/promises (lib/internal/fs/promises.js): node's async functions, each validating its arguments
// in node's order and then running the binding's operation off the loop. The functions that open a
// FileHandle and work on it (truncate, lchmod, and readFile and writeFile of a path under a signal
// or of an iterable) are async machines (agen), as are readFileHandle and writeFileHandle; readFile
// and writeFile of a path otherwise are one operation each.

const (
	kReadFileBufferLength        = 512 * 1024
	kReadFileUnknownBufferLength = 64 * 1024
	kWriteFileMaxChunkSize       = 512 * 1024
)

// asyncFn is an async function whose body runs up to its first await: what body throws rejects the
// promise it returns.
func (a *api) asyncFn(body func() (js.Value, error)) (js.Value, error) {
	v, err := body()
	if err != nil {
		return a.rejected(err)
	}
	return v, nil
}

func (a *api) promisesList() []export {
	return []export{
		{"access", 1, a.pAccess},
		{"copyFile", 3, a.pCopyFile},
		{"cp", 3, a.notImplemented("fs.promises.cp()", "recursive copy is not ported")},
		{"glob", 2, a.notImplemented("fs.promises.glob()", "glob is not ported")},
		{"open", 3, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) { return a.openHandle(c.Argument(0), c.Argument(1), c.Argument(2)) })
		}},
		{"opendir", 3, a.notImplemented("fs.promises.opendir()", "Dir is not ported")},
		{"rename", 2, a.pPaths("rename", "oldPath", "newPath")},
		{"truncate", 1, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) {
				return a.pathOp(c.Argument(0), a.val("r+"), js.Value{}, poTruncate, false, c.Argument(1))
			})
		}},
		{"rm", 2, a.pRm},
		{"rmdir", 2, a.pRmdir},
		{"mkdir", 2, a.pMkdir},
		{"readdir", 2, a.pReaddir},
		{"readlink", 2, a.pEncoded("readlink", "oldPath")},
		{"symlink", 3, a.pSymlink},
		{"lstat", 1, a.pStat("lstat")},
		{"stat", 1, a.pStat("stat")},
		{"statfs", 1, a.pStatfs},
		{"link", 2, a.pPaths("link", "existingPath", "newPath")},
		{"unlink", 1, a.pPaths("unlink", "path")},
		{"chmod", 2, a.pChmod},
		{"lchmod", 2, a.pLchmod},
		{"lchown", 3, a.pChown("lchown")},
		{"chown", 3, a.pChown("chown")},
		{"utimes", 3, a.pUtimes("utimes")},
		{"lutimes", 3, a.pUtimes("lutimes")},
		{"realpath", 2, a.pEncoded("realpath", "path", true)},
		{"mkdtemp", 2, a.pEncoded("mkdtemp", "prefix")},
		{"writeFile", 3, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) { return a.promisesWriteFile(c.Argument(0), c.Argument(1), c.Argument(2)) })
		}},
		{"appendFile", 3, a.pAppendFile},
		{"readFile", 2, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) { return a.promisesReadFile(c.Argument(0), c.Argument(1)) })
		}},
		{"watch", 1, a.notImplemented("fs.promises.watch()", "warp has no file watcher")},
	}
}

func (a *api) pAccess(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		m, err := a.validMode(c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("access", a.none, p, m)
	})
}

func (a *api) pCopyFile(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		src, err := a.validatedPath(c.Argument(0), "src")
		if err != nil {
			return js.Value{}, err
		}
		dest, err := a.validatedPath(c.Argument(1), "dest")
		if err != nil {
			return js.Value{}, err
		}
		m, err := a.copyMode(c.Argument(2))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("copyFile", a.none, src, dest, m)
	})
}

// pPaths is a function of paths named props, the binding's op of them.
func (a *api) pPaths(op string, props ...string) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			args := make([]any, len(props))
			for i, prop := range props {
				p, err := a.validatedPath(c.Argument(i), prop)
				if err != nil {
					return js.Value{}, err
				}
				args[i] = p
			}
			return a.promised(op, a.none, args...)
		})
	}
}

func (a *api) pRm(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		rec, force, err := a.rmdirOptions(c.Argument(1), true)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("rm", a.none, p, rec, force)
	})
}

func (a *api) pRmdir(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		mode, err := a.rmdirMode(c.Argument(1), rmdirStat, false)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("rmdir", a.none, p, mode)
	})
}

// pMkdir is node's: options destructured to recursive and mode, then the path, recursive, and the
// mode.
func (a *api) pMkdir(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		options := c.Argument(1)
		recursive, mode := a.val(false), a.val(0o777)
		switch {
		case options.IsNumber() || options.IsString():
			mode = options
		case options.IsObject():
			rec, err := options.Get("recursive")
			if err != nil {
				return js.Value{}, err
			}
			if !rec.IsUndefined() {
				recursive = rec
			}
			m, err := options.Get("mode")
			if err != nil {
				return js.Value{}, err
			}
			if !m.IsUndefined() {
				mode = m
			}
		}
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		if err := errors.ValidateBoolean(a.r, recursive, "options.recursive"); err != nil {
			return js.Value{}, err
		}
		m, err := a.parseFileMode(mode, "mode", 0o777, true)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("mkdir", func(res any) (js.Value, error) {
			if res == nil {
				return js.Value{}, nil
			}
			return a.b.toJS(res)
		}, p, m, recursive.ToBoolean())
	})
}

// pReaddir is node's: a recursive listing is readdirRecursive's, each directory read as it is
// found and the last one found listed next.
func (a *api) pReaddir(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		o, err := a.getOptions(c.Argument(1), nil)
		if err != nil {
			return js.Value{}, err
		}
		if o, err = a.copyObject(o); err != nil {
			return js.Value{}, err
		}
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		rec, err := o.Get("recursive")
		if err != nil {
			return js.Value{}, err
		}
		types, err := o.Get("withFileTypes")
		if err != nil {
			return js.Value{}, err
		}
		o = o.Keep()
		return a.promised("readdir", func(res any) (js.Value, error) { return a.readdirResult(res, o) },
			p, types.ToBoolean(), rec.ToBoolean(), true)
	})
}

// pEncoded is realpath, readlink or mkdtemp: the options, the path named prop, and a string result
// in options.encoding.
func (a *api) pEncoded(op, prop string, extra ...any) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			o, err := a.getOptions(c.Argument(1), nil)
			if err != nil {
				return js.Value{}, err
			}
			p, err := a.validatedPath(c.Argument(0), prop)
			if err != nil {
				return js.Value{}, err
			}
			if op == "mkdtemp" {
				if err := a.templateWarning(p); err != nil {
					return js.Value{}, err
				}
			}
			enc, err := o.Get("encoding")
			if err != nil {
				return js.Value{}, err
			}
			enc = enc.Keep()
			return a.promised(op, func(res any) (js.Value, error) {
				s, _ := res.(string)
				return a.encodeResult(s, enc)
			}, append([]any{p}, extra...)...)
		})
	}
}

func (a *api) pSymlink(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		typ := c.Argument(2)
		if err := errors.ValidateOneOf(a.r, typ, "type", a.val("dir"), a.val("file"), a.val("junction"), a.null(), js.Value{}); err != nil {
			return js.Value{}, err
		}
		target, err := a.validatedPath(c.Argument(0), "target")
		if err != nil {
			return js.Value{}, err
		}
		p, err := a.path(c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("symlink", a.none, target, p, typ)
	})
}

func (a *api) pStat(op string) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			p, err := a.path(c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			big, err := a.bigintOpt(c.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			return a.promised(op, func(res any) (js.Value, error) { return a.newStats(res.([]float64), big) }, p, true)
		})
	}
}

func (a *api) pStatfs(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		big, err := a.bigintOpt(c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("statfs", func(res any) (js.Value, error) { return a.newStatFs(res.([]float64), big) }, p)
	})
}

func (a *api) pChmod(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("chmod", a.none, p, m)
	})
}

// pLchmod is node's lchmod: fchmod of the link, opened O_WRONLY|O_SYMLINK, where there is
// O_SYMLINK.
func (a *api) pLchmod(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		sym, ok := oSymlink()
		if !ok {
			return js.Value{}, errors.Coded(a.r, "Error", "ERR_METHOD_NOT_IMPLEMENTED", "The lchmod() method is not implemented")
		}
		return a.pathOp(c.Argument(0), a.val(os.O_WRONLY|sym), js.Value{}, poChmod, false, c.Argument(1))
	})
}

func (a *api) pChown(op string) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			p, err := a.path(c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			for i, name := range []string{"uid", "gid"} {
				if err := errors.ValidateIntegerIn(a.r, c.Argument(1+i), name, -1, kMaxUserId); err != nil {
					return js.Value{}, err
				}
			}
			return a.promised(op, a.none, p, c.Argument(1), c.Argument(2))
		})
	}
}

func (a *api) pUtimes(op string) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			p, err := a.path(c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			at, err := a.toUnixTimestamp(c.Argument(1), "time")
			if err != nil {
				return js.Value{}, err
			}
			mt, err := a.toUnixTimestamp(c.Argument(2), "time")
			if err != nil {
				return js.Value{}, err
			}
			return a.promised(op, a.none, p, at, mt)
		})
	}
}

// openHandle is open(path, flags, mode)'s body: a promise of a FileHandle.
func (a *api) openHandle(path, flags, mode js.Value) (js.Value, error) {
	p, err := a.path(path)
	if err != nil {
		return js.Value{}, err
	}
	f, err := a.stringToFlags(flags, "flags")
	if err != nil {
		return js.Value{}, err
	}
	m, err := a.parseFileMode(mode, "mode", 0o666, true)
	if err != nil {
		return js.Value{}, err
	}
	return a.promised("open", func(res any) (js.Value, error) {
		native, err := a.newNativeHandle(res.(int))
		if err != nil {
			return js.Value{}, err
		}
		return a.newFileHandle(native)
	}, p, f, m)
}

func (a *api) pAppendFile(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		o, err := a.getOptions(c.Argument(2), a.options("encoding", "utf8", "mode", 0o666, "flag", "a"))
		if err != nil {
			return js.Value{}, err
		}
		if o, err = a.copyObject(o); err != nil {
			return js.Value{}, err
		}
		flag, err := o.Get("flag")
		if err != nil {
			return js.Value{}, err
		}
		if !flag.ToBoolean() {
			if err := o.Set("flag", "a"); err != nil {
				return js.Value{}, err
			}
		}
		return a.promisesWriteFile(c.Argument(0), c.Argument(1), o)
	})
}

// promisesWriteFile is writeFile(path, data, options)'s body. A path and a view written without a
// signal are the binding's writeFile.
func (a *api) promisesWriteFile(path, data, options js.Value) (js.Value, error) {
	r := a.r
	o, err := a.getOptions(options, a.options("encoding", "utf8", "mode", 0o666, "flag", "w", "flush", false))
	if err != nil {
		return js.Value{}, err
	}
	flag, err := o.Get("flag")
	if err != nil {
		return js.Value{}, err
	}
	if !flag.ToBoolean() {
		flag = a.val("w")
	}
	flush, err := o.Get("flush")
	if err != nil {
		return js.Value{}, err
	}
	if flush.IsNullish() {
		flush = a.val(false)
	}
	if err := errors.ValidateBoolean(r, flush, "options.flush"); err != nil {
		return js.Value{}, err
	}
	if !data.IsArrayBufferView() {
		iter, err := a.isCustomIterable(data)
		if err != nil {
			return js.Value{}, err
		}
		if !iter {
			if err := a.validateStringAfterView(data, "data"); err != nil {
				return js.Value{}, err
			}
			enc, err := o.Get("encoding")
			if err != nil {
				return js.Value{}, err
			}
			if !enc.ToBoolean() {
				enc = a.val("utf8")
			}
			b, _, err := a.toBuffer(data, enc)
			if err != nil {
				return js.Value{}, err
			}
			if data, err = buffer.WrapBytes(r, b); err != nil {
				return js.Value{}, err
			}
		}
	}
	signal, err := o.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateAbortSignal(r, signal, "options.signal"); err != nil {
		return js.Value{}, err
	}
	if fh, err := a.isFileHandle(path); err != nil || fh {
		if err != nil {
			return js.Value{}, err
		}
		enc, err := o.Get("encoding")
		if err != nil {
			return js.Value{}, err
		}
		return a.writeFileHandle(path, data, signal, enc)
	}
	if err := a.throwIfAborted(signal); err != nil {
		return js.Value{}, err
	}
	mode, err := o.Get("mode")
	if err != nil {
		return js.Value{}, err
	}
	if signal.IsUndefined() && data.IsArrayBufferView() {
		p, err := a.path(path)
		if err != nil {
			return js.Value{}, err
		}
		f, err := a.stringToFlags(flag, "flags")
		if err != nil {
			return js.Value{}, err
		}
		m, err := a.parseFileMode(mode, "mode", 0o666, true)
		if err != nil {
			return js.Value{}, err
		}
		view, err := a.asBytes(data)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("writeFile", a.none, p, view, f, m, flush.ToBoolean())
	}
	enc, err := o.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	return a.pathOp(path, flag, mode, poWrite, flush.ToBoolean(), data, signal, enc)
}

// promisesReadFile is readFile(path, options)'s body. A path read without a signal is the binding's
// readFile.
func (a *api) promisesReadFile(path, options js.Value) (js.Value, error) {
	o, err := a.getOptions(options, a.options("flag", "r"))
	if err != nil {
		return js.Value{}, err
	}
	flag, err := o.Get("flag")
	if err != nil {
		return js.Value{}, err
	}
	if !flag.ToBoolean() {
		flag = a.val("r")
	}
	if fh, err := a.isFileHandle(path); err != nil || fh {
		if err != nil {
			return js.Value{}, err
		}
		return a.readFileHandle(path, o)
	}
	signal, err := o.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	if err := a.throwIfAborted(signal); err != nil {
		return js.Value{}, err
	}
	enc, err := o.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	whole := signal.IsUndefined()
	if whole && enc.ToBoolean() {
		if _, whole, err = nodeutil.NormalizeEncoding(a.r, enc); err != nil {
			return js.Value{}, err
		}
	}
	if !whole {
		return a.pathOp(path, flag, a.val(0o666), poRead, false, o)
	}
	p, err := a.path(path)
	if err != nil {
		return js.Value{}, err
	}
	f, err := a.stringToFlags(flag, "flags")
	if err != nil {
		return js.Value{}, err
	}
	enc = enc.Keep()
	return a.promised("readFile", func(res any) (js.Value, error) {
		buf, err := a.b.toJS(res)
		if err != nil || !enc.ToBoolean() {
			return buf, err
		}
		return a.invoke(buf, "toString", enc)
	}, p, f, false)
}

// isCustomIterable is node's isCustomIterable: an object with an async or sync iterator, not a
// view.
func (a *api) isCustomIterable(obj js.Value) (bool, error) {
	if !obj.IsObject() || obj.IsArrayBufferView() {
		return false, nil
	}
	for _, sym := range []js.Value{a.fh.symAsyncIterator, a.fh.symIterator} {
		f, err := obj.GetKey(sym)
		if err != nil || f.IsFunction() {
			return f.IsFunction(), err
		}
	}
	return false, nil
}

// ── the machines ────────────────────────────────────────────────────────────────────────────────

func (a *api) installMachines() error {
	r, s := a.r, a.fh
	m, err := agen.Of(r)
	if err != nil {
		return err
	}
	s.m = m
	s.kFsCall = m.Register(agen.Kind{Step: a.fsCallStep})
	s.kReadFH = m.Register(agen.Kind{Step: a.readFHStep})
	s.kWriteFH = m.Register(agen.Kind{Step: a.writeFHStep})
	s.kPathOp = m.Register(agen.Kind{Step: a.pathOpStep})
	g, err := r.GlobalObject()
	if err != nil {
		return err
	}
	sym, err := g.Get("Symbol")
	if err != nil {
		return err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	buf, err := a.require("buffer")
	if err != nil {
		return err
	}
	if s.bufferCtor, err = buf.Get("Buffer"); err != nil {
		return err
	}
	for _, f := range []struct {
		dst  *js.Value
		src  js.Value
		name string
	}{{&s.symIterator, sym, "iterator"}, {&s.symAsyncIterator, sym, "asyncIterator"},
		{&s.arrayPush, prim, "ArrayPrototypePush"}, {&s.arrayJoin, prim, "ArrayPrototypeJoin"},
		{&s.bufferFrom, s.bufferCtor, "from"}, {&s.bufferConcat, s.bufferCtor, "concat"}} {
		v, err := f.src.Get(f.name)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	s.bufferCtor = s.bufferCtor.Keep()
	return nil
}

// The bodies a path machine runs on the FileHandle it opened.
const (
	poTruncate = iota
	poChmod
	poRead
	poWrite
)

// A path machine's fields: the handle, the body and its arguments, the handle's close as
// handleFdClose got it, and the body's completion.
const (
	poHandle = agen.MFields + iota
	poBody
	poArg0
	poArg1
	poArg2
	poFlush
	poClose
	poOK
	poValue
	poEnd
	poFields = poEnd - agen.MFields
)

const (
	poOpened = iota
	poDone
	poSynced
	poClosed
)

// pathOp is `const fd = await open(path, flags, mode)` and then handleFdClose of the body's
// promise on fd (handleFdSync's of it when flush).
func (a *api) pathOp(path, flags, mode js.Value, body int, flush bool, args ...js.Value) (js.Value, error) {
	m := a.fh.m
	st, err := m.Async(a.fh.kPathOp, poFields)
	if err != nil {
		return js.Value{}, err
	}
	for i, v := range args {
		if err := st.SetInternalField(poArg0+i, v); err != nil {
			return js.Value{}, err
		}
	}
	if err := st.SetInternalFieldNumber(poBody, float64(body)); err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(poFlush, a.r.Bool(flush)); err != nil {
		return js.Value{}, err
	}
	open, err := a.openHandle(path, flags, mode)
	if err != nil {
		if open, err = a.rejected(err); err != nil {
			return js.Value{}, err
		}
	}
	return agen.Field(st, agen.MPromise), m.Await(st, open, poOpened)
}

func (a *api) pathOpBody(st, h js.Value) (js.Value, error) {
	arg := func(i int) js.Value { return agen.Field(st, poArg0+i) }
	switch agen.IntField(st, poBody) {
	case poTruncate:
		return a.hTruncate(h, []js.Value{arg(0)})
	case poChmod:
		return a.hChmod(h, []js.Value{arg(0)})
	case poRead:
		return a.readFileHandle(h, arg(0))
	}
	return a.writeFileHandle(h, arg(0), arg(1), arg(2))
}

func (a *api) pathOpStep(st js.Value, phase int, ok bool, v js.Value) error {
	m := a.fh.m
	switch phase {
	case poOpened:
		if !ok {
			return m.End(st, agen.Throwing(v))
		}
		if err := st.SetInternalField(poHandle, v); err != nil {
			return err
		}
		p, err := a.pathOpBody(st, v)
		if err != nil {
			if p, err = a.rejected(err); err != nil {
				return err
			}
		}
		closeFn, err := v.Get("close")
		if err != nil {
			return m.EndErr(st, err)
		}
		if err := st.SetInternalField(poClose, closeFn); err != nil {
			return err
		}
		return m.Await(st, p, poDone)
	case poDone:
		if ok && agen.Field(st, poFlush).ToBoolean() {
			if err := st.SetInternalField(poValue, v); err != nil {
				return err
			}
			s, err := a.invoke(agen.Field(st, poHandle), "sync")
			if err != nil {
				if s, err = a.rejected(err); err != nil {
					return err
				}
			}
			return m.Await(st, s, poSynced)
		}
	case poSynced:
		if ok {
			v = agen.Field(st, poValue)
		}
	case poClosed:
		opOK, opV := agen.Field(st, poOK).ToBoolean(), agen.Field(st, poValue)
		switch {
		case ok && opOK:
			return m.End(st, agen.Normal(opV))
		case ok:
			return m.End(st, agen.Throwing(opV))
		case opOK:
			return m.End(st, agen.Throwing(v))
		}
		e, err := a.aggregateTwoErrors(v, opV)
		if err != nil {
			return m.EndErr(st, err)
		}
		return m.End(st, agen.Throwing(e))
	}
	if err := st.SetInternalField(poOK, a.r.Bool(ok)); err != nil {
		return err
	}
	if err := st.SetInternalField(poValue, v); err != nil {
		return err
	}
	c, err := agen.Field(st, poClose).Call(js.Value{})
	if err != nil {
		if c, err = a.rejected(err); err != nil {
			return err
		}
	}
	return m.Await(st, c, poClosed)
}

// readFileHandle's fields: its arguments, the decoder of an encoding, what is read so far (decoded
// strings, or the buffers of a file of no size), the buffer read into and the counts.
const (
	rfHandle = agen.MFields + iota
	rfSignal
	rfEncoding
	rfDecoder
	rfParts
	rfBuffer
	rfSize
	rfLength
	rfTotal
	rfOffset
	rfChunked
	rfEnd
	rfFields = rfEnd - agen.MFields
)

const (
	rfStat = iota
	rfRead
)

// readFileHandle is node's readFileHandle(filehandle, options).
func (a *api) readFileHandle(h, options js.Value) (js.Value, error) {
	m := a.fh.m
	st, err := m.Async(a.fh.kReadFH, rfFields)
	if err != nil {
		return js.Value{}, err
	}
	p := agen.Field(st, agen.MPromise)
	if err := a.readFHStart(st, h, options); err != nil {
		return p, m.EndErr(st, err)
	}
	return p, nil
}

func (a *api) readFHStart(st, h, options js.Value) error {
	signal, err := a.opt(options, "signal")
	if err != nil {
		return err
	}
	enc, err := a.opt(options, "encoding")
	if err != nil {
		return err
	}
	parts, err := a.r.NewArray()
	if err != nil {
		return err
	}
	for i, v := range []js.Value{h, signal, enc, js.Value{}, parts} {
		if err := st.SetInternalField(rfHandle+i, v); err != nil {
			return err
		}
	}
	if enc.ToBoolean() {
		dec, err := a.stringDecoder(enc)
		if err != nil {
			return err
		}
		if err := st.SetInternalField(rfDecoder, dec); err != nil {
			return err
		}
	}
	if err := a.throwIfAborted(signal); err != nil {
		return err
	}
	fdv, err := h.Get("fd")
	if err != nil {
		return err
	}
	fd, err := a.fd(fdv)
	if err != nil {
		return err
	}
	p, err := a.promised("fstat", func(res any) (js.Value, error) {
		f := res.([]float64)
		if uint32(f[1])&0o170000 != 0o100000 {
			return a.val(0), nil
		}
		return a.val(f[8]), nil
	}, fd)
	if err != nil {
		return err
	}
	return a.fh.m.Await(st, p, rfStat)
}

func (a *api) stringDecoder(enc js.Value) (js.Value, error) {
	if !a.fh.stringDecoder.IsFunction() {
		sd, err := a.require("string_decoder")
		if err != nil {
			return js.Value{}, err
		}
		ctor, err := sd.Get("StringDecoder")
		if err != nil {
			return js.Value{}, err
		}
		a.fh.stringDecoder = ctor.Keep()
	}
	return a.r.New(a.fh.stringDecoder, enc)
}

func (a *api) readFHStep(st js.Value, phase int, ok bool, v js.Value) error {
	m := a.fh.m
	if !ok {
		return m.End(st, agen.Throwing(v))
	}
	var err error
	if phase == rfStat {
		err = a.readFHStat(st, v)
	} else {
		err = a.readFHRead(st, v)
	}
	if err != nil {
		return m.EndErr(st, err)
	}
	return nil
}

func numField(st js.Value, i int) float64 {
	f, _ := agen.Field(st, i).ToNumber()
	return f
}

func (a *api) setNumbers(st js.Value, kv ...float64) error {
	for i := 0; i+1 < len(kv); i += 2 {
		if err := st.SetInternalFieldNumber(int(kv[i]), kv[i+1]); err != nil {
			return err
		}
	}
	return nil
}

func (a *api) readFHStat(st, sizeV js.Value) error {
	if err := a.throwIfAborted(agen.Field(st, rfSignal)); err != nil {
		return err
	}
	size, _ := sizeV.ToNumber()
	length := size
	if agen.Field(st, rfEncoding).ToBoolean() {
		length = math.Min(size, kReadFileBufferLength)
	}
	if length == 0 {
		length = kReadFileUnknownBufferLength
	}
	if size > kIoMaxLength {
		e, err := a.errValue(fileTooLarge(int64(size)))
		if err != nil {
			return err
		}
		return a.r.Throw(e)
	}
	buf, err := buffer.AllocUnsafeSlow(a.r, a.val(length))
	if err != nil {
		return err
	}
	if err := st.SetInternalField(rfBuffer, buf); err != nil {
		return err
	}
	if err := st.SetInternalField(rfChunked, a.r.Bool(length > kReadFileBufferLength)); err != nil {
		return err
	}
	if err := a.setNumbers(st, rfSize, size, rfLength, length, rfTotal, 0, rfOffset, 0); err != nil {
		return err
	}
	return a.readFHNext(st)
}

func (a *api) readFHNext(st js.Value) error {
	if err := a.throwIfAborted(agen.Field(st, rfSignal)); err != nil {
		return err
	}
	length := numField(st, rfLength)
	if agen.Field(st, rfChunked).ToBoolean() {
		length = math.Min(numField(st, rfSize)-numField(st, rfTotal), kReadFileBufferLength)
		if err := st.SetInternalFieldNumber(rfLength, length); err != nil {
			return err
		}
	}
	fdv, err := agen.Field(st, rfHandle).Get("fd")
	if err != nil {
		return err
	}
	fd, err := fdv.ToInt32()
	if err != nil {
		return err
	}
	p, err := a.promised("read", a.count, fd, agen.Field(st, rfBuffer), numField(st, rfOffset), length, -1)
	if err != nil {
		return err
	}
	return a.fh.m.Await(st, p, rfRead)
}

func (a *api) push(arr, v js.Value) error {
	_, err := a.fh.arrayPush.Call(js.Value{}, arr, v)
	return err
}

func (a *api) readFHRead(st, nV js.Value) error {
	m := a.fh.m
	n, _ := nV.ToNumber()
	size, total := numField(st, rfSize), numField(st, rfTotal)+n
	if err := st.SetInternalFieldNumber(rfTotal, total); err != nil {
		return err
	}
	buf, enc, parts := agen.Field(st, rfBuffer), agen.Field(st, rfEncoding), agen.Field(st, rfParts)
	bl, err := buf.Length()
	if err != nil {
		return err
	}
	bufLen := float64(bl)
	chunked, noSize := agen.Field(st, rfChunked).ToBoolean(), size == 0
	if n == 0 || total == size || (n != bufLen && !chunked && !noSize) {
		single := n == total
		check := n
		if chunked {
			check = total
		}
		if check != bufLen {
			if buf, err = a.invoke(buf, "subarray", a.val(0), a.val(check)); err != nil {
				return err
			}
		}
		if !enc.ToBoolean() {
			if noSize && !single {
				if err := a.push(parts, buf); err != nil {
					return err
				}
				all, err := a.fh.bufferConcat.Call(a.fh.bufferCtor, parts, a.val(total))
				if err != nil {
					return err
				}
				return m.End(st, agen.Normal(all))
			}
			return m.End(st, agen.Normal(buf))
		}
		if single {
			s, err := a.invoke(buf, "toString", enc)
			if err != nil {
				return err
			}
			return m.End(st, agen.Normal(s))
		}
		s, err := a.invoke(agen.Field(st, rfDecoder), "end", buf)
		if err != nil {
			return err
		}
		if err := a.push(parts, s); err != nil {
			return err
		}
		all, err := a.fh.arrayJoin.Call(js.Value{}, parts, a.val(""))
		if err != nil {
			return err
		}
		return m.End(st, agen.Normal(all))
	}
	read := buf
	if n != bufLen {
		if read, err = a.invoke(buf, "subarray", a.val(0), a.val(n)); err != nil {
			return err
		}
	}
	switch {
	case enc.ToBoolean():
		s, err := a.invoke(agen.Field(st, rfDecoder), "write", read)
		if err != nil {
			return err
		}
		if err := a.push(parts, s); err != nil {
			return err
		}
	case size != 0:
		if err := st.SetInternalFieldNumber(rfOffset, total); err != nil {
			return err
		}
	default:
		if err := a.push(parts, read); err != nil {
			return err
		}
		next, err := buffer.AllocUnsafeSlow(a.r, a.val(kReadFileUnknownBufferLength))
		if err != nil {
			return err
		}
		if err := st.SetInternalField(rfBuffer, next); err != nil {
			return err
		}
	}
	return a.readFHNext(st)
}

// writeFileHandle's fields: its arguments, the iterable's chunk being written and what is left of
// it (of the view, and where it is at), the exception the loop closes the iterator for, and the
// for await's iterator.
const (
	wfHandle = agen.MFields + iota
	wfData
	wfSignal
	wfEncoding
	wfChunk
	wfRemaining
	wfOffset
	wfThrown
	wfIter
	wfEnd    = wfIter + agen.ItFields
	wfFields = wfEnd - agen.MFields
)

const (
	wfNext = iota
	wfWrote
	wfViewWrote
	wfClosed
)

// writeFileHandle is node's writeFileHandle(filehandle, data, signal, encoding).
func (a *api) writeFileHandle(h, data, signal, encoding js.Value) (js.Value, error) {
	m := a.fh.m
	st, err := m.Async(a.fh.kWriteFH, wfFields)
	if err != nil {
		return js.Value{}, err
	}
	p := agen.Field(st, agen.MPromise)
	for i, v := range []js.Value{h, data, signal, encoding} {
		if err := st.SetInternalField(wfHandle+i, v); err != nil {
			return js.Value{}, err
		}
	}
	if err := a.writeFHStart(st, data); err != nil {
		return p, m.EndErr(st, err)
	}
	return p, nil
}

func (a *api) writeFHStart(st, data js.Value) error {
	m := a.fh.m
	if err := a.throwIfAborted(agen.Field(st, wfSignal)); err != nil {
		return err
	}
	iter, err := a.isCustomIterable(data)
	if err != nil {
		return err
	}
	if iter {
		if err := m.GetAsyncIterator(st, wfIter, data, false); err != nil {
			return err
		}
		return m.IterNext(st, wfIter, js.Value{}, false, wfNext)
	}
	n, err := a.byteLengthOpt(data)
	if err != nil {
		return err
	}
	if n == 0 {
		return m.End(st, agen.Normal(js.Value{}))
	}
	if err := a.setNumbers(st, wfRemaining, n, wfOffset, 0); err != nil {
		return err
	}
	return a.writeFHView(st)
}

// writeFHView is the view loop's write of up to kWriteFileMaxChunkSize bytes.
func (a *api) writeFHView(st js.Value) error {
	if err := a.throwIfAborted(agen.Field(st, wfSignal)); err != nil {
		return err
	}
	remaining := numField(st, wfRemaining)
	p, err := a.hWrite(agen.Field(st, wfHandle), []js.Value{agen.Field(st, wfData), agen.Field(st, wfOffset),
		a.val(math.Min(kWriteFileMaxChunkSize, remaining))})
	if err != nil {
		if p, err = a.rejected(err); err != nil {
			return err
		}
	}
	return a.fh.m.Await(st, p, wfViewWrote)
}

// bytesWritten is a write's { bytesWritten }.
func bytesWritten(res js.Value) (float64, error) {
	v, err := res.Get("bytesWritten")
	if err != nil {
		return 0, err
	}
	return v.ToNumber()
}

func (a *api) writeFHStep(st js.Value, phase int, ok bool, v js.Value) error {
	m := a.fh.m
	var next bool
	var err error
	switch phase {
	case wfNext:
		if !ok {
			return m.End(st, agen.Throwing(v))
		}
		done, val, err := m.IterResult(v, false)
		if err != nil {
			return m.EndErr(st, err)
		}
		if done {
			return m.End(st, agen.Normal(js.Value{}))
		}
		next, err = a.writeFHChunk(st, val)
		if err != nil {
			return a.writeFHClose(st, err)
		}
	case wfWrote:
		if !ok {
			return a.writeFHClose(st, a.r.Throw(v))
		}
		if next, err = a.writeFHWrote(st, v); err != nil {
			return a.writeFHClose(st, err)
		}
	case wfViewWrote:
		if !ok {
			return m.End(st, agen.Throwing(v))
		}
		n, err := bytesWritten(v)
		if err != nil {
			return m.EndErr(st, err)
		}
		remaining := numField(st, wfRemaining) - n
		if err := a.setNumbers(st, wfRemaining, remaining, wfOffset, numField(st, wfOffset)+n); err != nil {
			return err
		}
		if remaining <= 0 {
			return m.End(st, agen.Normal(js.Value{}))
		}
		if err := a.writeFHView(st); err != nil {
			return m.EndErr(st, err)
		}
		return nil
	case wfClosed:
		return m.End(st, m.Closed(agen.Throwing(agen.Field(st, wfThrown)), ok, v))
	}
	if !next {
		return nil
	}
	if err := m.IterNext(st, wfIter, js.Value{}, false, wfNext); err != nil {
		return m.EndErr(st, err)
	}
	return nil
}

// writeFHChunk is the for await's body for chunk buf, up to its first write; next when there is
// nothing to write.
func (a *api) writeFHChunk(st, buf js.Value) (bool, error) {
	if err := a.throwIfAborted(agen.Field(st, wfSignal)); err != nil {
		return false, err
	}
	toWrite := buf
	if !buf.IsArrayBufferView() {
		enc := agen.Field(st, wfEncoding)
		if !enc.ToBoolean() {
			enc = a.val("utf8")
		}
		var err error
		if toWrite, err = a.fh.bufferFrom.Call(a.fh.bufferCtor, buf, enc); err != nil {
			return false, err
		}
	}
	bl, err := toWrite.Get("byteLength")
	if err != nil {
		return false, err
	}
	n, _ := bl.ToNumber()
	if err := st.SetInternalField(wfChunk, toWrite); err != nil {
		return false, err
	}
	if err := st.SetInternalFieldNumber(wfRemaining, n); err != nil {
		return false, err
	}
	return a.writeFHChunkWrite(st)
}

func (a *api) writeFHChunkWrite(st js.Value) (bool, error) {
	remaining := numField(st, wfRemaining)
	if !(remaining > 0) {
		return true, nil
	}
	toWrite := agen.Field(st, wfChunk)
	bl, err := toWrite.Get("byteLength")
	if err != nil {
		return false, err
	}
	total, _ := bl.ToNumber()
	p, err := a.hWrite(agen.Field(st, wfHandle), []js.Value{toWrite, a.val(total - remaining),
		a.val(math.Min(kWriteFileMaxChunkSize, remaining))})
	if err != nil {
		if p, err = a.rejected(err); err != nil {
			return false, err
		}
	}
	return false, a.fh.m.Await(st, p, wfWrote)
}

func (a *api) writeFHWrote(st, res js.Value) (bool, error) {
	n, err := bytesWritten(res)
	if err != nil {
		return false, err
	}
	if err := st.SetInternalFieldNumber(wfRemaining, numField(st, wfRemaining)-n); err != nil {
		return false, err
	}
	if err := a.throwIfAborted(agen.Field(st, wfSignal)); err != nil {
		return false, err
	}
	return a.writeFHChunkWrite(st)
}

// writeFHClose closes the for await's iterator for what the body threw, err, and ends with it.
func (a *api) writeFHClose(st js.Value, err error) error {
	m := a.fh.m
	c, err := agen.Thrown(err)
	if err != nil {
		return err
	}
	if err := st.SetInternalField(wfThrown, c.Value); err != nil {
		return err
	}
	waits, err := m.AsyncClose(st, wfIter, c, wfClosed)
	if err != nil || waits {
		return err
	}
	return m.End(st, c)
}
