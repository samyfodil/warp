package fs

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/require"
)

// The fs API: node's lib/fs.js, argument handling and defaults, over the binding's operations.

type api struct {
	r *js.Runtime
	b *binding

	exports, emptyObject, promises   js.Value
	stats, statsProto, bigStatsProto js.Value
	statFsProto                      js.Value
	dirent, direntProto, kType       js.Value
	direntStats                      js.Value
	fileHandle, fileHandleProto      js.Value
	fh                               *fhState
	dir                              *dirState
	readStream, writeStream          js.Value // fs.js's variables behind its stream accessors
	fileReadStream, fileWriteStream  js.Value
	streamRead, streamWrite          js.Value // internal/fs/streams' classes
	streamsLoaded                    bool
	webFns                           *webStreamFns
	watch                            *watchState
	watchGen                         *watchGens
	cp                               *cpState
	globK                            *globKinds
	resolveT                         *js.FunctionTemplate // a promise's resolve, data the promise

	rmdirWarnChecked, rmdirWarned, templateWarned bool
}

func (a *api) require(id string) (js.Value, error) { return require.Require(a.r, id) }

func call(cb js.Value, args ...js.Value) error {
	_, err := cb.Call(js.Value{}, args...)
	return err
}

func (a *api) null() js.Value { return a.val(nil) }

// run runs binding op name on args: in place when done is nil (its result, or what it throws),
// else off the loop, done getting the result or the error on the loop.
func (a *api) run(name string, done func(res any, err error) error, args ...any) (any, error) {
	vals := make([]js.Value, len(args))
	for i, x := range args {
		if v, ok := x.(js.Value); ok {
			vals[i] = v
		} else {
			vals[i] = a.val(x)
		}
	}
	return a.b.run(name, vals, done)
}

// errValue is the JS error of a binding operation's failure.
func (a *api) errValue(err error) (js.Value, error) { return jsError(a.r, err) }

// plain is the binding's own callback protocol: cb(err), or cb(null[, value]).
func (a *api) plain(cb js.Value) func(any, error) error {
	return a.then(cb, func(res any) ([]js.Value, error) {
		if res == nil {
			return nil, nil
		}
		v, err := a.b.toJS(res)
		return []js.Value{v}, err
	})
}

// then calls cb(err) on a failure, else cb(null, values...).
func (a *api) then(cb js.Value, values func(res any) ([]js.Value, error)) func(any, error) error {
	return func(res any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return call(cb, e)
		}
		vs, err := values(res)
		if err != nil {
			return err
		}
		return call(cb, append([]js.Value{a.null()}, vs...)...)
	}
}

// nextTick is process.nextTick(fn, ...args).
func (a *api) nextTick(fn js.Value, args ...js.Value) error {
	if loop := eventloop.Get(a.r); loop != nil {
		nt, err := loop.NextTick()
		if err != nil {
			return err
		}
		return call(nt, append([]js.Value{fn}, args...)...)
	}
	job, err := a.r.NewFunction("", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, call(fn, args...)
	})
	if err != nil {
		return err
	}
	return a.r.QueueJob(job)
}

func (a *api) maybeCallback(cb js.Value) (js.Value, error) { return cb, a.validateFunction(cb) }

func or(vs ...js.Value) js.Value {
	for _, v := range vs {
		if v.ToBoolean() {
			return v
		}
	}
	return vs[len(vs)-1]
}

func (a *api) readFileFlags(options js.Value, name string) (int, error) {
	flag, err := options.Get("flag")
	if err != nil {
		return 0, err
	}
	return a.stringToFlags(flag, name)
}

// ── readFile / writeFile / appendFile ───────────────────────────────────────────────────────────

func (a *api) readFileSync(c js.FunctionCall) (js.Value, error) {
	options, err := a.getOptions(c.Argument(1), a.options("flag", "r"))
	if err != nil {
		return js.Value{}, err
	}
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	// UTF-8 is node's readFileUtf8 (an int32 as the fd it is, the flags always); else an fd is
	// validated and read with no flags, a path validated and then opened with options.flag.
	utf8 := isUTF8Name(enc)
	var t pathOrFd
	if utf8 {
		t, err = a.int32Target(c.Argument(0))
	} else {
		t, err = a.target(c.Argument(0), "path")
	}
	if err != nil {
		return js.Value{}, err
	}
	var flags int
	if utf8 || !t.isFd {
		if flags, err = a.readFileFlags(options, "flags"); err != nil {
			return js.Value{}, err
		}
	}
	res, err := a.run("readFile", nil, t.js(a), flags, utf8)
	if err != nil {
		return js.Value{}, err
	}
	buf, err := a.b.toJS(res)
	if err != nil {
		return js.Value{}, err
	}
	if enc, err = options.Get("encoding"); err != nil {
		return js.Value{}, err
	}
	return a.encodeData(buf, enc)
}

// readFile is node's: an fd is read from a tick (one out of range throws there), a path after the
// signal, options.flag and the path are checked; an open or fstat failure is the callback's, and
// then a signal aborted meanwhile.
func (a *api) readFile(c js.FunctionCall) (js.Value, error) {
	cb, err := a.maybeCallback(or(c.Argument(2), c.Argument(1)))
	if err != nil {
		return js.Value{}, err
	}
	options, err := a.getOptions(c.Argument(1), a.options("flag", "r"))
	if err != nil {
		return js.Value{}, err
	}
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	path := c.Argument(0)
	isFd, err := a.isFd(path)
	if err != nil {
		return js.Value{}, err
	}
	signal, err := options.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	var t pathOrFd
	var flags int
	if isFd {
		fd, _ := path.ToInt32()
		if fd < 0 {
			tick, err := a.r.NewFunction("tick", func(js.FunctionCall) (js.Value, error) {
				_, err := a.fd(a.val(fd))
				return js.Value{}, err
			})
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, a.nextTick(tick)
		}
		t = pathOrFd{fd: int(fd), isFd: true}
	} else {
		if ab, err := a.checkAborted(signal, cb); err != nil || ab {
			return js.Value{}, err
		}
		if flags, err = a.readFileFlags(options, "options.flag"); err != nil {
			return js.Value{}, err
		}
		p, err := a.validatedPath(path, "path")
		if err != nil {
			return js.Value{}, err
		}
		t = pathOrFd{path: p}
	}
	cb, enc, signal = cb.Keep(), enc.Keep(), signal.Keep()
	deliver := a.then(cb, func(res any) ([]js.Value, error) {
		buf, err := a.b.toJS(res)
		if err != nil {
			return nil, err
		}
		data, err := a.encodeData(buf, enc)
		return []js.Value{data}, err
	})
	read := func() error {
		_, err := a.run("readFile", func(res any, werr error) error {
			if !failedIn(werr, "open", "fstat") {
				if ab, err := a.checkAborted(signal, cb); err != nil || ab {
					return err
				}
			}
			return deliver(res, werr)
		}, t.js(a), flags, false)
		return err
	}
	if !t.isFd || signal.IsNullish() {
		return js.Value{}, read()
	}
	// An fd's position is the program's: node stats it and reads nothing once the signal is aborted.
	_, err = a.run("fstat", func(_ any, werr error) error {
		if werr != nil {
			return deliver(nil, werr)
		}
		if ab, err := a.checkAborted(signal, cb); err != nil || ab {
			return err
		}
		return read()
	}, t.fd)
	return js.Value{}, err
}

func (a *api) writeOptions(options js.Value, flag string) (js.Value, error) {
	return a.getOptions(options, a.options("encoding", "utf8", "mode", 0o666, "flag", flag, "flush", false))
}

// flushOption is options.flush ?? false, validated.
func (a *api) flushOption(options js.Value) (bool, error) {
	flush, err := options.Get("flush")
	if err != nil || flush.IsNullish() {
		return false, err
	}
	return flush.ToBoolean(), errors.ValidateBoolean(a.r, flush, "options.flush")
}

// dataBuffer is the binding's data argument, node's `isArrayBufferView(data) ? data :
// Buffer.from(data, options.encoding || 'utf8')` after validateStringAfterArrayBufferView.
func (a *api) dataBuffer(data, options js.Value) (js.Value, error) {
	if data.IsArrayBufferView() {
		return data, nil
	}
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	bytes, _, err := a.toBuffer(data, enc)
	if err != nil {
		return js.Value{}, err
	}
	return buffer.WrapBytes(a.r, bytes)
}

// openArgs are fs.open's and openSync's checks of the path, flags and mode, in their orders: open
// parses the mode before the flags, openSync after.
func (a *api) openArgs(path, flag, mode js.Value, async bool) (p string, flags, perm int, err error) {
	if p, err = a.validatedPath(path, "path"); err != nil {
		return
	}
	if async {
		if perm, err = a.parseFileMode(mode, "mode", 0o666, true); err != nil {
			return
		}
		flags, err = a.stringToFlags(flag, "flags")
		return
	}
	if flags, err = a.stringToFlags(flag, "flags"); err != nil {
		return
	}
	perm, err = a.parseFileMode(mode, "mode", 0o666, true)
	return
}

// writeFileSyncWith is node's writeFileSync: a string in UTF-8 goes to its C++ fast path, which
// takes an int32 as the fd it is and checks the flags and the mode whatever the target (and does
// not flush); anything else is a buffer written to a validated fd, or to the path opened with
// openSync's checks.
func (a *api) writeFileSyncWith(path, data, options js.Value) error {
	flush, err := a.flushOption(options)
	if err != nil {
		return err
	}
	flag, err := options.Get("flag")
	if err != nil {
		return err
	}
	flag = or(flag, a.val("w"))
	var enc js.Value
	if data.IsString() {
		if enc, err = options.Get("encoding"); err != nil {
			return err
		}
	}
	if isUTF8Name(enc) {
		t, err := a.int32Target(path)
		if err != nil {
			return err
		}
		flags, err := a.stringToFlags(flag, "flags")
		if err != nil {
			return err
		}
		mode, err := options.Get("mode")
		if err != nil {
			return err
		}
		perm, err := a.parseFileMode(mode, "mode", 0o666, true)
		if err != nil {
			return err
		}
		bytes, _, err := a.toBuffer(data, enc)
		if err != nil {
			return err
		}
		d, err := buffer.WrapBytes(a.r, bytes)
		if err != nil {
			return err
		}
		_, err = a.run("writeFile", nil, t.js(a), d, flags, perm, false)
		return err
	}
	d, err := a.dataBuffer(data, options)
	if err != nil {
		return err
	}
	isFd, err := a.isFd(path)
	if err != nil {
		return err
	}
	if isFd {
		fd, err := a.fd(path)
		if err != nil {
			return err
		}
		_, err = a.run("writeFile", nil, fd, d, 0, 0, flush)
		return err
	}
	mode, err := options.Get("mode")
	if err != nil {
		return err
	}
	p, flags, perm, err := a.openArgs(path, flag, mode, false)
	if err != nil {
		return err
	}
	_, err = a.run("writeFile", nil, p, d, flags, perm, flush)
	return err
}

func (a *api) writeFileSync(c js.FunctionCall) (js.Value, error) {
	options, err := a.writeOptions(c.Argument(2), "w")
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.writeFileSyncWith(c.Argument(0), c.Argument(1), options)
}

// writeFileWith is node's writeFile once cb is checked: to an fd, the signal is checked and then
// the fd; to a path, the signal and then fs.open's checks. With a signal the path is opened first and
// the signal checked again before the write, as node's writeAll does, so a write aborted meanwhile
// leaves the file opened (created, truncated) and unwritten.
func (a *api) writeFileWith(path, data, options, cb js.Value) error {
	flag, err := options.Get("flag")
	if err != nil {
		return err
	}
	flag = or(flag, a.val("w"))
	flush, err := a.flushOption(options)
	if err != nil {
		return err
	}
	d, err := a.dataBuffer(data, options)
	if err != nil {
		return err
	}
	isFd, err := a.isFd(path)
	if err != nil {
		return err
	}
	signal, err := options.Get("signal")
	if err != nil {
		return err
	}
	if ab, err := a.checkAborted(signal, cb); err != nil || ab {
		return err
	}
	if isFd {
		fd, err := a.fd(path)
		if err != nil {
			return err
		}
		_, err = a.run("writeFile", a.plain(cb.Keep()), fd, d, 0, 0, flush)
		return err
	}
	mode, err := options.Get("mode")
	if err != nil {
		return err
	}
	p, flags, perm, err := a.openArgs(path, flag, mode, true)
	if err != nil {
		return err
	}
	if signal.IsNullish() {
		_, err = a.run("writeFile", a.plain(cb.Keep()), p, d, flags, perm, flush)
		return err
	}
	return a.writeAborting(p, d.Keep(), flags, perm, flush, cb.Keep(), signal.Keep())
}

// writeAborting is writeFile to path under a signal: open, then (the signal not aborted) write and
// close, the callback getting the first failure, aggregated with close's.
func (a *api) writeAborting(path string, data js.Value, flags, perm int, flush bool, cb, signal js.Value) error {
	closed := func(fd any, failure js.Value) error {
		_, err := a.run("close", func(_ any, werr error) error {
			var closeErr js.Value
			if werr != nil {
				var err error
				if closeErr, err = a.errValue(werr); err != nil {
					return err
				}
			}
			e, err := a.aggregateTwoErrors(closeErr, failure)
			if err != nil {
				return err
			}
			if !e.ToBoolean() {
				e = a.null()
			}
			return call(cb, e)
		}, fd)
		return err
	}
	_, err := a.run("open", func(fd any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return call(cb, e)
		}
		if ab, err := a.aborted(signal); err != nil || ab {
			if err != nil {
				return err
			}
			e, err := a.abortError(signal)
			if err != nil {
				return err
			}
			return closed(fd, e)
		}
		_, err := a.run("writeFile", func(_ any, werr error) error {
			var failure js.Value
			if werr != nil {
				var err error
				if failure, err = a.errValue(werr); err != nil {
					return err
				}
			}
			return closed(fd, failure)
		}, fd, data, 0, 0, flush)
		return err
	}, path, flags, perm)
	return err
}

func (a *api) writeFile(c js.FunctionCall) (js.Value, error) {
	cb, err := a.maybeCallback(or(c.Argument(3), c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	options, err := a.writeOptions(c.Argument(2), "w")
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.writeFileWith(c.Argument(0), c.Argument(1), options, cb)
}

func (a *api) appendOptions(path, options js.Value) (js.Value, error) {
	o, err := a.writeOptions(options, "a")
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
	force := !flag.ToBoolean()
	if !force {
		if force, err = a.isFd(path); err != nil {
			return js.Value{}, err
		}
	}
	if force {
		if err := o.Set("flag", "a"); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (a *api) appendFileSync(c js.FunctionCall) (js.Value, error) {
	o, err := a.appendOptions(c.Argument(0), c.Argument(2))
	if err != nil {
		return js.Value{}, err
	}
	o, err = a.writeOptions(o, "w")
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.writeFileSyncWith(c.Argument(0), c.Argument(1), o)
}

func (a *api) appendFile(c js.FunctionCall) (js.Value, error) {
	cb, err := a.maybeCallback(or(c.Argument(3), c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	o, err := a.appendOptions(c.Argument(0), c.Argument(2))
	if err != nil {
		return js.Value{}, err
	}
	o, err = a.writeOptions(o, "w")
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.writeFileWith(c.Argument(0), c.Argument(1), o, cb)
}

// ── exists / access ─────────────────────────────────────────────────────────────────────────────

func (a *api) existsSync(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		if _, ok := err.(*js.Exception); ok {
			return a.val(false), nil
		}
		return js.Value{}, err
	}
	res, err := a.run("exists", nil, p)
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) exists(c js.FunctionCall) (js.Value, error) {
	cb, err := a.maybeCallback(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	cb = cb.Keep()
	suppressed, err := a.r.NewScopedFunction("suppressedCallback", func(sc js.FunctionCall) (js.Value, error) {
		return js.Value{}, call(cb, a.val(!sc.Argument(0).ToBoolean()))
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := a.accessWith(c.Argument(0), a.val(0), suppressed); err != nil {
		if _, ok := err.(*js.Exception); ok {
			return js.Value{}, call(cb, a.val(false))
		}
		return js.Value{}, err
	}
	return js.Value{}, nil
}

func (a *api) accessSync(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	mode, err := a.validMode(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("access", nil, p, mode)
	return js.Value{}, err
}

func (a *api) accessWith(path, mode, cb js.Value) error {
	if mode.IsFunction() {
		cb, mode = mode, a.val(0)
	}
	p, err := a.path(path)
	if err != nil {
		return err
	}
	if err := a.validateFunction(cb); err != nil {
		return err
	}
	m, err := a.validMode(mode)
	if err != nil {
		return err
	}
	_, err = a.run("access", a.plain(cb.Keep()), p, m)
	return err
}

func (a *api) access(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, a.accessWith(c.Argument(0), c.Argument(1), c.Argument(2))
}

// ── stat / lstat / fstat ────────────────────────────────────────────────────────────────────────

// bigintOpt is options.bigint of an options parameter defaulting to { bigint: false }, as the
// binding takes it: true only for true.
func (a *api) bigintOpt(options js.Value) (bool, error) {
	if options.IsNull() {
		return false, a.r.ThrowTypeError("Cannot read properties of null (reading 'bigint')")
	}
	if !options.IsObject() {
		return false, nil
	}
	v, err := options.Get("bigint")
	return v.IsBool() && v.ToBoolean(), err
}

// statSyncOf is statSync or lstatSync: the path, options.bigint, then options.throwIfNoEntry, which
// only false turns off.
func (a *api) statSyncOf(op string, c js.FunctionCall) (js.Value, error) {
	options := c.Argument(1)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	big, err := a.bigintOpt(options)
	if err != nil {
		return js.Value{}, err
	}
	throw := true
	if options.IsObject() {
		t, err := options.Get("throwIfNoEntry")
		if err != nil {
			return js.Value{}, err
		}
		throw = !(t.IsBool() && !t.ToBoolean())
	}
	res, err := a.run(op, nil, p, throw)
	if err != nil || res == nil {
		return js.Value{}, err
	}
	return a.newStats(res.(statVals), big)
}

func (a *api) statSync(c js.FunctionCall) (js.Value, error)  { return a.statSyncOf("stat", c) }
func (a *api) lstatSync(c js.FunctionCall) (js.Value, error) { return a.statSyncOf("lstat", c) }

// fstatSync reads options.bigint before the binding checks the fd.
func (a *api) fstatSync(c js.FunctionCall) (js.Value, error) {
	big, err := a.bigintOpt(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("fstat", nil, fd)
	if err != nil {
		return js.Value{}, err
	}
	return a.newStats(res.(statVals), big)
}

func (a *api) statsCallback(cb, options js.Value) (func(any, error) error, error) {
	if err := a.validateFunction(cb); err != nil {
		return nil, err
	}
	big, err := a.bigintOpt(options)
	if err != nil {
		return nil, err
	}
	return a.then(cb.Keep(), func(res any) ([]js.Value, error) {
		s, err := a.newStats(res.(statVals), big)
		return []js.Value{s}, err
	}), nil
}

func (a *api) statOf(op string, c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, a.emptyObject
	}
	done, err := a.statsCallback(cb, options)
	if err != nil {
		return js.Value{}, err
	}
	if op == "fstat" {
		fd, err := a.fd(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		_, err = a.run(op, done, fd)
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run(op, done, p, true)
	return js.Value{}, err
}

func (a *api) stat(c js.FunctionCall) (js.Value, error)  { return a.statOf("stat", c) }
func (a *api) lstat(c js.FunctionCall) (js.Value, error) { return a.statOf("lstat", c) }
func (a *api) fstat(c js.FunctionCall) (js.Value, error) { return a.statOf("fstat", c) }

func (a *api) statfsSync(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	big, err := a.bigintOpt(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("statfs", nil, p)
	if err != nil {
		return js.Value{}, err
	}
	return a.newStatFs(res.([]float64), big)
}

func (a *api) statfs(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, a.emptyObject
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	big, err := a.bigintOpt(options)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("statfs", a.then(cb.Keep(), func(res any) ([]js.Value, error) {
		s, err := a.newStatFs(res.([]float64), big)
		return []js.Value{s}, err
	}), p)
	return js.Value{}, err
}

// ── readdir / mkdir / rm / rmdir / unlink / rename / copyFile ───────────────────────────────────

func (a *api) readdirArgs(path, options js.Value) (string, js.Value, bool, bool, error) {
	o, err := a.getOptions(options, nil)
	if err != nil {
		return "", js.Value{}, false, false, err
	}
	p, err := a.path(path)
	if err != nil {
		return "", js.Value{}, false, false, err
	}
	rec, err := o.Get("recursive")
	if err != nil {
		return "", js.Value{}, false, false, err
	}
	if !rec.IsNullish() {
		if err := errors.ValidateBoolean(a.r, rec, "options.recursive"); err != nil {
			return "", js.Value{}, false, false, err
		}
	}
	types, err := o.Get("withFileTypes")
	if err != nil {
		return "", js.Value{}, false, false, err
	}
	return p, o, types.ToBoolean(), rec.ToBoolean(), nil
}

func (a *api) readdirResult(res any, options js.Value) (js.Value, error) {
	types, err := options.Get("withFileTypes")
	if err != nil {
		return js.Value{}, err
	}
	if types.ToBoolean() {
		d, _ := res.(dirents)
		items := make([]js.Value, len(d))
		for i, e := range d {
			name, _ := e[0].(string)
			typ, _ := e[1].(int)
			dir, _ := e[2].(string)
			if items[i], err = a.newDirent(name, typ, dir); err != nil {
				return js.Value{}, err
			}
		}
		return a.r.NewArray(items...)
	}
	names, _ := res.([]string)
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	items := make([]js.Value, len(names))
	for i, n := range names {
		if items[i], err = a.encodeResult(n, enc); err != nil {
			return js.Value{}, err
		}
	}
	return a.r.NewArray(items...)
}

func (a *api) readdirSync(c js.FunctionCall) (js.Value, error) {
	p, o, types, rec, err := a.readdirArgs(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("readdir", nil, p, types, rec)
	if err != nil {
		return js.Value{}, err
	}
	return a.readdirResult(res, o)
}

func (a *api) readdir(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	if c.Argument(1).IsFunction() {
		cb = c.Argument(1)
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	p, o, types, rec, err := a.readdirArgs(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	o = o.Keep()
	_, err = a.run("readdir", a.then(cb.Keep(), func(res any) ([]js.Value, error) {
		v, err := a.readdirResult(res, o)
		return []js.Value{v}, err
	}), p, types, rec)
	return js.Value{}, err
}

func (a *api) mkdirArgs(path, options js.Value) (string, int, bool, error) {
	mode := 0o777
	recursive := a.val(false)
	var err error
	switch {
	case options.IsNumber() || options.IsString():
		if mode, err = a.parseFileMode(options, "mode", 0, false); err != nil {
			return "", 0, false, err
		}
	case options.ToBoolean():
		rec, err := options.Get("recursive")
		if err != nil {
			return "", 0, false, err
		}
		if !rec.IsUndefined() {
			recursive = rec
		}
		m, err := options.Get("mode")
		if err != nil {
			return "", 0, false, err
		}
		if !m.IsUndefined() {
			if mode, err = a.parseFileMode(m, "options.mode", 0, false); err != nil {
				return "", 0, false, err
			}
		}
	}
	if err := errors.ValidateBoolean(a.r, recursive, "options.recursive"); err != nil {
		return "", 0, false, err
	}
	p, err := a.path(path)
	return p, mode, recursive.ToBoolean(), err
}

func (a *api) mkdirSync(c js.FunctionCall) (js.Value, error) {
	p, mode, rec, err := a.mkdirArgs(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("mkdir", nil, p, mode, rec)
	if err != nil || !rec {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) mkdir(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	p, mode, rec, err := a.mkdirArgs(c.Argument(0), options)
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("mkdir", a.plain(cb.Keep()), p, mode, rec)
	return js.Value{}, err
}

// rmdirOptions is validateRmdirOptions(options, defaults) (rm adds force).
func (a *api) rmdirOptions(options js.Value, rm bool) (recursive, force bool, err error) {
	defaults := a.options("retryDelay", 100, "maxRetries", 0, "recursive", false)
	if rm {
		defaults = a.options("recursive", false, "force", false, "retryDelay", 100, "maxRetries", 0)
	}
	o, err := defaults()
	if err != nil {
		return false, false, err
	}
	if !options.IsUndefined() {
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return false, false, err
		}
		if o, err = a.spread(o, options); err != nil {
			return false, false, err
		}
	}
	get := func(k string) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = o.Get(k)
		return v
	}
	rec := get("recursive")
	if err != nil {
		return false, false, err
	}
	if err := errors.ValidateBoolean(a.r, rec, "options.recursive"); err != nil {
		return false, false, err
	}
	if err := errors.ValidateInt32(a.r, get("retryDelay"), "options.retryDelay", 0, math.MaxInt32); err != nil {
		return false, false, err
	}
	if err := errors.ValidateUint32(a.r, get("maxRetries"), "options.maxRetries", false); err != nil {
		return false, false, err
	}
	if !rm {
		return rec.ToBoolean(), false, err
	}
	f := get("force")
	if err != nil {
		return false, false, err
	}
	if err := errors.ValidateBoolean(a.r, f, "options.force"); err != nil {
		return false, false, err
	}
	return rec.ToBoolean(), f.ToBoolean(), nil
}

func (a *api) rmSync(c js.FunctionCall) (js.Value, error) {
	rec, force, err := a.rmdirOptions(c.Argument(1), true)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("rm", nil, p, rec, force)
	return js.Value{}, err
}

func (a *api) rm(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	rec, force, err := a.rmdirOptions(options, true)
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("rm", a.plain(cb.Keep()), p, rec, force)
	return js.Value{}, err
}

// The binding's rmdir modes.
const (
	rmdirPlain = iota
	rmdirLstat
	rmdirStat
)

// rmdirMode validates rmdir's options: rmdirPlain, or recursive (lstat- or stat-checked). A
// truthy options?.recursive warns DEP0147, before the validation (warnFirst, the callback and sync
// forms) or after it (fs.promises).
func (a *api) rmdirMode(options js.Value, recursive int, warnFirst bool) (int, error) {
	var rec js.Value
	if options.IsObject() {
		var err error
		if rec, err = options.Get("recursive"); err != nil {
			return 0, err
		}
	}
	if warnFirst && rec.ToBoolean() {
		if err := a.rmdirRecursiveWarning(); err != nil {
			return 0, err
		}
	}
	r, _, err := a.rmdirOptions(options, false)
	if err != nil || !r {
		return rmdirPlain, err
	}
	if !warnFirst {
		if err := a.rmdirRecursiveWarning(); err != nil {
			return 0, err
		}
	}
	return recursive, nil
}

// rmdirRecursiveWarning is emitRecursiveRmdirWarning: DEP0147 once, never under
// process.noDeprecation.
func (a *api) rmdirRecursiveWarning() error {
	if !a.rmdirWarnChecked {
		a.rmdirWarnChecked = true
		process, err := a.require("process")
		if err != nil {
			return err
		}
		nd, err := process.Get("noDeprecation")
		if err != nil {
			return err
		}
		a.rmdirWarned = nd.ToBoolean()
	}
	if a.rmdirWarned {
		return nil
	}
	a.rmdirWarned = true
	return a.emitWarning("In future versions of Node.js, fs.rmdir(path, { recursive: true }) will be removed. "+
		"Use fs.rm(path, { recursive: true }) instead", "DeprecationWarning", "DEP0147")
}

// templateWarning is warnOnNonPortableTemplate: once, for a mkdtemp prefix ending in X.
func (a *api) templateWarning(prefix string) error {
	if a.templateWarned || !strings.HasSuffix(prefix, "X") {
		return nil
	}
	a.templateWarned = true
	return a.emitWarning("mkdtemp() templates ending with X are not portable. For details see: https://nodejs.org/api/fs.html")
}

// emitWarning is process.emitWarning(args...).
func (a *api) emitWarning(args ...string) error {
	process, err := a.require("process")
	if err != nil {
		return err
	}
	emit, err := process.Get("emitWarning")
	if err != nil {
		return err
	}
	vals := make([]js.Value, len(args))
	for i, s := range args {
		vals[i] = a.val(s)
	}
	_, err = emit.Call(process, vals...)
	return err
}

func (a *api) rmdirSync(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	mode, err := a.rmdirMode(c.Argument(1), rmdirLstat, true)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("rmdir", nil, p, mode)
	return js.Value{}, err
}

func (a *api) rmdir(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	mode, err := a.rmdirMode(options, rmdirLstat, true)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("rmdir", a.plain(cb.Keep()), p, mode)
	return js.Value{}, err
}

// pathsOp is a binding operation over validated paths (props names them), sync or with a callback
// first validated.
func (a *api) pathsOp(op string, c js.FunctionCall, cbFirst bool, props ...string) (js.Value, error) {
	var done func(any, error) error
	cb := c.Argument(len(props))
	if cbFirst {
		if err := a.validateFunction(cb); err != nil {
			return js.Value{}, err
		}
	}
	args := make([]any, len(props))
	for i, p := range props {
		s, err := a.validatedPath(c.Argument(i), p)
		if err != nil {
			return js.Value{}, err
		}
		args[i] = s
	}
	if cbFirst {
		done = a.plain(cb.Keep())
	}
	_, err := a.run(op, done, args...)
	return js.Value{}, err
}

func (a *api) unlinkSync(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("unlink", c, false, "path")
}
func (a *api) unlink(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("unlink", c, true, "path")
}
func (a *api) renameSync(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("rename", c, false, "oldPath", "newPath")
}
func (a *api) rename(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("rename", c, true, "oldPath", "newPath")
}
func (a *api) linkSync(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("link", c, false, "existingPath", "newPath")
}
func (a *api) link(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("link", c, true, "existingPath", "newPath")
}

func (a *api) copyFileSync(c js.FunctionCall) (js.Value, error) {
	src, err := a.validatedPath(c.Argument(0), "src")
	if err != nil {
		return js.Value{}, err
	}
	dest, err := a.validatedPath(c.Argument(1), "dest")
	if err != nil {
		return js.Value{}, err
	}
	mode, err := a.copyMode(c.Argument(2))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("copyFile", nil, src, dest, mode)
	return js.Value{}, err
}

func (a *api) copyFile(c js.FunctionCall) (js.Value, error) {
	mode, cb := c.Argument(2), c.Argument(3)
	if mode.IsFunction() {
		cb, mode = mode, a.val(0)
	}
	src, err := a.validatedPath(c.Argument(0), "src")
	if err != nil {
		return js.Value{}, err
	}
	dest, err := a.validatedPath(c.Argument(1), "dest")
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	m, err := a.copyMode(mode)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("copyFile", a.plain(cb.Keep()), src, dest, m)
	return js.Value{}, err
}

// ── realpath / readlink / mkdtemp: a string result in an encoding ──────────────────────────────

func (a *api) encodedSync(op, prop string, c js.FunctionCall, extra ...any) (js.Value, error) {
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
	res, err := a.run(op, nil, append([]any{p}, extra...)...)
	if err != nil {
		return js.Value{}, err
	}
	enc, err := o.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	s, _ := res.(string)
	return a.encodeResult(s, enc)
}

func (a *api) encodedAsync(op, prop string, path, options, cb js.Value, extra ...any) error {
	o, err := a.getOptions(options, nil)
	if err != nil {
		return err
	}
	p, err := a.validatedPath(path, prop)
	if err != nil {
		return err
	}
	if op == "mkdtemp" {
		if err := a.templateWarning(p); err != nil {
			return err
		}
	}
	o = o.Keep()
	_, err = a.run(op, a.then(cb.Keep(), func(res any) ([]js.Value, error) {
		enc, err := o.Get("encoding")
		if err != nil {
			return nil, err
		}
		s, _ := res.(string)
		v, err := a.encodeResult(s, enc)
		return []js.Value{v}, err
	}), append([]any{p}, extra...)...)
	return err
}

func (a *api) realpathSync(c js.FunctionCall) (js.Value, error) {
	return a.encodedSync("realpath", "path", c, false)
}

func (a *api) realpathSyncNative(c js.FunctionCall) (js.Value, error) {
	return a.encodedSync("realpath", "path", c, true)
}

func (a *api) realpath(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb = options
	} else if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.encodedAsync("realpath", "path", c.Argument(0), options, cb, false)
}

func (a *api) realpathNative(c js.FunctionCall) (js.Value, error) {
	cb := or(c.Argument(2), c.Argument(1))
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.encodedAsync("realpath", "path", c.Argument(0), c.Argument(1), cb, true)
}

func (a *api) readlinkSync(c js.FunctionCall) (js.Value, error) {
	return a.encodedSync("readlink", "oldPath", c)
}

func (a *api) readlink(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	if c.Argument(1).IsFunction() {
		cb = c.Argument(1)
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.encodedAsync("readlink", "oldPath", c.Argument(0), c.Argument(1), cb)
}

func (a *api) mkdtempSync(c js.FunctionCall) (js.Value, error) {
	return a.encodedSync("mkdtemp", "prefix", c)
}

func (a *api) mkdtemp(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	if c.Argument(1).IsFunction() {
		cb = c.Argument(1)
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.encodedAsync("mkdtemp", "prefix", c.Argument(0), c.Argument(1), cb)
}

// ── open / close ────────────────────────────────────────────────────────────────────────────────

func (a *api) openSync(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	flags, err := a.stringToFlags(c.Argument(1), "flags")
	if err != nil {
		return js.Value{}, err
	}
	mode, err := a.parseFileMode(c.Argument(2), "mode", 0o666, true)
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("open", nil, p, flags, mode)
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) open(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	flags, mode, cb := c.Argument(1), 0o666, c.Argument(3)
	switch {
	case len(c.Arguments) < 3:
		cb, flags = c.Argument(1), a.val("r")
	case c.Argument(2).IsFunction():
		cb = c.Argument(2)
	default:
		if mode, err = a.parseFileMode(c.Argument(2), "mode", 0o666, true); err != nil {
			return js.Value{}, err
		}
	}
	f, err := a.stringToFlags(flags, "flags")
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("open", a.plain(cb.Keep()), p, f, mode)
	return js.Value{}, err
}

func (a *api) closeSync(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("close", nil, fd)
	return js.Value{}, err
}

func (a *api) close(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	cb := c.Argument(1)
	if cb.IsUndefined() {
		// defaultCloseCallback: an error is an uncaught exception.
		_, err = a.run("close", func(_ any, werr error) error {
			if werr == nil {
				return nil
			}
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return a.r.Throw(e)
		}, fd)
		return js.Value{}, err
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("close", a.plain(cb.Keep()), fd)
	return js.Value{}, err
}

// ── read / write / writev ───────────────────────────────────────────────────────────────────────

// readParams reads { offset = 0, length = buffer.byteLength - offset, position = null } from params.
func (a *api) readParams(params, buffer js.Value, defBuffer bool) (buf, offset, length, position js.Value, err error) {
	src := params
	if src.IsNullish() {
		src = a.emptyObject
	}
	buf = buffer
	if defBuffer {
		if buf, err = src.Get("buffer"); err != nil {
			return
		}
		if buf.IsUndefined() {
			if buf, err = buffer16K(a.r); err != nil {
				return
			}
		}
	}
	if offset, err = src.Get("offset"); err != nil {
		return
	}
	if offset.IsUndefined() {
		offset = a.val(0)
	}
	if length, err = src.Get("length"); err != nil {
		return
	}
	if length.IsUndefined() {
		bl, err2 := a.byteLengthOpt(buf)
		if err2 != nil {
			err = err2
			return
		}
		o, _ := offset.ToNumber()
		length = a.val(bl - o)
		if offset.IsBigInt() || (!offset.IsNumber() && !offset.IsUndefined()) {
			if length, err = a.subtract(a.val(bl), offset); err != nil {
				return
			}
		}
	}
	if position, err = src.Get("position"); err != nil {
		return
	}
	if position.IsUndefined() {
		position = a.null()
	}
	return
}

func buffer16K(r *js.Runtime) (js.Value, error) { return buffer.Alloc(r, 16384) }

// byteLengthOpt is buffer?.byteLength as a number (NaN when absent).
func (a *api) byteLengthOpt(buf js.Value) (float64, error) {
	if buf.IsNullish() {
		return math.NaN(), nil
	}
	v, err := buf.Get("byteLength")
	if err != nil {
		return 0, err
	}
	if v.IsUndefined() {
		return math.NaN(), nil
	}
	return v.ToNumber()
}

// subtract is x - y with JS's semantics.
func (a *api) subtract(x, y js.Value) (js.Value, error) {
	fx, err := x.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	fy, err := y.ToNumber()
	return a.val(fx - fy), err
}

// toInt32Value is length |= 0.
func toInt32Value(v js.Value) (int32, error) {
	if v.IsBigInt() {
		return 0, nil
	}
	f, err := v.ToNumber()
	return toInt32(f), err
}

func (a *api) readSync(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buf := c.Argument(1)
	if err := a.validateBuffer(buf, "buffer"); err != nil {
		return js.Value{}, err
	}
	offset, length, position := c.Argument(2), c.Argument(3), c.Argument(4)
	if len(c.Arguments) <= 3 || (c.Argument(2).IsObject() || c.Argument(2).IsNull()) {
		if !c.Argument(2).IsNullish() {
			if err := errors.ValidateObject(a.r, c.Argument(2), "options", 0); err != nil {
				return js.Value{}, err
			}
		}
		if _, offset, length, position, err = a.readParams(c.Argument(2), buf, false); err != nil {
			return js.Value{}, err
		}
	}
	if offset.IsUndefined() {
		offset = a.val(0)
	} else if err := errors.ValidateIntegerIn(a.r, offset, "offset", 0, 1<<53-1); err != nil {
		return js.Value{}, err
	}
	n, err := toInt32Value(length)
	if err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		return a.val(0), nil
	}
	bl, err := a.byteLengthOpt(buf)
	if err != nil {
		return js.Value{}, err
	}
	if bl == 0 {
		return js.Value{}, errors.ArgValue(a.r, "buffer", buf, "is empty and cannot be written")
	}
	off, _ := offset.ToNumber()
	if err := a.offsetLengthRead(off, float64(n), bl); err != nil {
		return js.Value{}, err
	}
	if position.IsNullish() {
		position = a.val(-1)
	}
	if err := a.validatePosition(position, "position"); err != nil {
		return js.Value{}, err
	}
	view, err := a.asBytes(buf)
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("read", nil, fd, view, off, n, positionNumber(position))
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

// asBytes views an ArrayBufferView as a Uint8Array, as the binding reads and writes it.
func (a *api) asBytes(view js.Value) (js.Value, error) {
	u8, err := a.isUint8Array(view)
	if err != nil || u8 {
		return view, err
	}
	g, err := a.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := g.Get("Uint8Array")
	if err != nil {
		return js.Value{}, err
	}
	ab, err := view.Get("buffer")
	if err != nil {
		return js.Value{}, err
	}
	off, err := view.Get("byteOffset")
	if err != nil {
		return js.Value{}, err
	}
	n, err := view.Get("byteLength")
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(ctor, ab, off, n)
}

func (a *api) read(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buf, offset, length, position, cb := c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5)
	if n := len(c.Arguments); n <= 4 {
		var params js.Value
		hasParams := false
		switch n {
		case 4:
			if !c.Argument(2).IsNullish() {
				if err := errors.ValidateObject(a.r, c.Argument(2), "options", 0); err != nil {
					return js.Value{}, err
				}
			}
			cb, params, hasParams = c.Argument(3), c.Argument(2), true
		case 3:
			if !buf.IsArrayBufferView() {
				params, hasParams = buf, true
				src := params
				if src.IsNullish() {
					src = a.emptyObject
				}
				if buf, err = src.Get("buffer"); err != nil {
					return js.Value{}, err
				}
				if buf.IsUndefined() {
					if buf, err = buffer16K(a.r); err != nil {
						return js.Value{}, err
					}
				}
			}
			cb = c.Argument(2)
		default:
			cb = buf
			if buf, err = buffer16K(a.r); err != nil {
				return js.Value{}, err
			}
		}
		if hasParams && !params.IsNullish() {
			if err := errors.ValidateObject(a.r, params, "options", 0); err != nil {
				return js.Value{}, err
			}
		}
		if _, offset, length, position, err = a.readParams(params, buf, false); err != nil {
			return js.Value{}, err
		}
	}
	if err := a.validateBuffer(buf, "buffer"); err != nil {
		return js.Value{}, err
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	if offset.IsNullish() {
		offset = a.val(0)
	} else if err := errors.ValidateIntegerIn(a.r, offset, "offset", 0, 1<<53-1); err != nil {
		return js.Value{}, err
	}
	n, err := toInt32Value(length)
	if err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		tick, err := a.r.NewScopedFunction("tick", func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, call(cb, a.null(), a.val(0), buf)
		})
		if err != nil {
			return js.Value{}, err
		}
		cb, buf = cb.Keep(), buf.Keep()
		return js.Value{}, a.nextTick(tick)
	}
	bl, err := a.byteLengthOpt(buf)
	if err != nil {
		return js.Value{}, err
	}
	if bl == 0 {
		return js.Value{}, errors.ArgValue(a.r, "buffer", buf, "is empty and cannot be written")
	}
	off, _ := offset.ToNumber()
	if err := a.offsetLengthRead(off, float64(n), bl); err != nil {
		return js.Value{}, err
	}
	if position.IsNullish() {
		position = a.val(-1)
	} else if err := a.validatePosition(position, "position"); err != nil {
		return js.Value{}, err
	}
	view, err := a.asBytes(buf)
	if err != nil {
		return js.Value{}, err
	}
	cb, buf = cb.Keep(), buf.Keep()
	_, err = a.run("read", a.counted(cb, buf), fd, view, off, n, positionNumber(position))
	return js.Value{}, err
}

// counted calls cb(err, n || 0, buf).
func (a *api) counted(cb, buf js.Value) func(any, error) error {
	return func(res any, werr error) error {
		e := a.null()
		n := a.val(0)
		var err error
		if werr != nil {
			e, err = a.errValue(werr)
		} else {
			n, err = a.count(res)
		}
		if err != nil {
			return err
		}
		return call(cb, e, n, buf)
	}
}

// writeArgs is node's writeArgs: [bytes, offset, length, position] for the binding.
func (a *api) writeArgs(buf, offsetOrOptions, length, position js.Value) (js.Value, float64, float64, float64, error) {
	offset := offsetOrOptions
	if buf.IsArrayBufferView() {
		if offset.IsObject() || offset.IsNull() {
			params := offsetOrOptions
			if params.IsNull() {
				params = a.emptyObject
			}
			var err error
			if _, offset, length, position, err = a.readParams(params, buf, false); err != nil {
				return js.Value{}, 0, 0, 0, err
			}
		}
		bl, err := a.byteLengthOpt(buf)
		if err != nil {
			return js.Value{}, 0, 0, 0, err
		}
		if offset.IsNullish() {
			offset = a.val(0)
		} else if err := errors.ValidateIntegerIn(a.r, offset, "offset", 0, 1<<53-1); err != nil {
			return js.Value{}, 0, 0, 0, err
		}
		off, _ := offset.ToNumber()
		if !length.IsNumber() {
			length = a.val(bl - off)
		}
		n, _ := length.ToNumber()
		pos := -1.0
		if position.IsNumber() {
			pos, _ = position.ToNumber()
		}
		if err := a.offsetLengthWrite(off, n, length, bl); err != nil {
			return js.Value{}, 0, 0, 0, err
		}
		view, err := a.asBytes(buf)
		return view, off, n, pos, err
	}
	if err := a.validateStringAfterView(buf, "buffer"); err != nil {
		return js.Value{}, 0, 0, 0, err
	}
	if err := a.validateEncoding(buf, length); err != nil {
		return js.Value{}, 0, 0, 0, err
	}
	b, n, err := a.stringBytes(buf, length)
	return b, 0, n, positionOrCurrent(offset), err
}

func (a *api) writeSync(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	b, off, n, pos, err := a.writeArgs(c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("write", nil, fd, b, off, n, pos)
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) write(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buf, offset, length, position, cb := c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5)
	var b js.Value
	var off, n, pos float64
	if buf.IsArrayBufferView() {
		if cb, err = a.maybeCallback(or(cb, position, length, offset)); err != nil {
			return js.Value{}, err
		}
		if offset.IsFunction() {
			offset = js.Value{}
		}
		if length.IsFunction() {
			length = js.Value{}
		}
		if position.IsFunction() {
			position = js.Value{}
		}
		b, off, n, pos, err = a.writeArgs(buf, offset, length, position)
	} else {
		if err := a.validateStringAfterView(buf, "buffer"); err != nil {
			return js.Value{}, err
		}
		if !position.IsFunction() {
			if offset.IsFunction() {
				position, offset = offset, a.null()
			} else {
				position = length
			}
			length = a.val("utf8")
		}
		if cb, err = a.maybeCallback(position); err != nil {
			return js.Value{}, err
		}
		b, off, n, pos, err = a.writeArgs(buf, offset, length, js.Value{})
	}
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("write", a.counted(cb.Keep(), buf.Keep()), fd, b, off, n, pos)
	return js.Value{}, err
}

func (a *api) validateBufferArray(buffers js.Value) error {
	if !buffers.IsArray() {
		return errors.ArgType(a.r, "buffers", []string{"ArrayBufferView[]"}, buffers)
	}
	n, err := buffers.Length()
	if err != nil {
		return err
	}
	for i := int64(0); i < n; i++ {
		v, err := buffers.GetKey(a.val(i))
		if err != nil {
			return err
		}
		if !v.IsArrayBufferView() {
			return errors.ArgType(a.r, "buffers", []string{"ArrayBufferView[]"}, buffers)
		}
	}
	return nil
}

// concatViews is Buffer.concat(buffers.map(asBytes)).
func (a *api) concatViews(buffers js.Value) (js.Value, int, error) {
	n, err := buffers.Length()
	if err != nil {
		return js.Value{}, 0, err
	}
	var all []byte
	for i := int64(0); i < n; i++ {
		v, err := buffers.GetKey(a.val(i))
		if err != nil {
			return js.Value{}, 0, err
		}
		p, _ := a.r.Bytes(v)
		all = append(all, p...)
	}
	b, err := buffer.WrapBytes(a.r, all)
	return b, len(all), err
}

func positionOrCurrent(p js.Value) float64 {
	if p.IsNumber() {
		f, _ := p.ToNumber()
		return f
	}
	return -1
}

func (a *api) writevSync(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateBufferArray(c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	if n, err := c.Argument(1).Length(); err != nil || n == 0 {
		return a.val(0), err
	}
	b, n, err := a.concatViews(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("write", nil, fd, b, 0, n, positionOrCurrent(c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) writev(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buffers := c.Argument(1)
	if err := a.validateBufferArray(buffers); err != nil {
		return js.Value{}, err
	}
	cb, err := a.maybeCallback(or(c.Argument(3), c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	if n, err := buffers.Length(); err != nil {
		return js.Value{}, err
	} else if n == 0 {
		return js.Value{}, a.nextTick(cb, a.null(), a.val(0), buffers)
	}
	b, n, err := a.concatViews(buffers)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("write", a.counted(cb.Keep(), buffers.Keep()), fd, b, 0, n, positionOrCurrent(c.Argument(2)))
	return js.Value{}, err
}

func (a *api) readvSync(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateBufferArray(c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	res, err := a.run("readv", nil, fd, c.Argument(1), positionOrCurrent(c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) readv(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buffers := c.Argument(1)
	if err := a.validateBufferArray(buffers); err != nil {
		return js.Value{}, err
	}
	cb, err := a.maybeCallback(or(c.Argument(3), c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("readv", a.counted(cb.Keep(), buffers.Keep()), fd, buffers, positionOrCurrent(c.Argument(2)))
	return js.Value{}, err
}

// ── fsync / truncate / chmod / chown / utimes / symlink ─────────────────────────────────────────

func (a *api) fdOp(op string, c js.FunctionCall, withCb bool) (js.Value, error) {
	var done func(any, error) error
	if withCb {
		cb := c.Argument(1)
		if err := a.validateFunction(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run(op, done, fd)
	return js.Value{}, err
}

func (a *api) fsyncSync(c js.FunctionCall) (js.Value, error) { return a.fdOp("fsync", c, false) }
func (a *api) fsync(c js.FunctionCall) (js.Value, error)     { return a.fdOp("fsync", c, true) }
func (a *api) fdatasyncSync(c js.FunctionCall) (js.Value, error) {
	return a.fdOp("fdatasync", c, false)
}
func (a *api) fdatasync(c js.FunctionCall) (js.Value, error) { return a.fdOp("fdatasync", c, true) }

func (a *api) truncLen(len js.Value) (float64, error) {
	if err := errors.ValidateInteger(a.r, len, "len"); err != nil {
		return 0, err
	}
	f, _ := len.ToNumber()
	return math.Max(0, f), nil
}

func (a *api) ftruncateSync(c js.FunctionCall) (js.Value, error) {
	l := c.Argument(1)
	if l.IsUndefined() {
		l = a.val(0)
	}
	n, err := a.truncLen(l)
	if err != nil {
		return js.Value{}, err
	}
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("ftruncate", nil, fd, n)
	return js.Value{}, err
}

func (a *api) ftruncateWith(fdV, l, cb js.Value) error {
	if l.IsUndefined() {
		l = a.val(0)
	}
	if l.IsFunction() {
		cb, l = l, a.val(0)
	}
	fd, err := a.fd(fdV)
	if err != nil {
		return err
	}
	n, err := a.truncLen(l)
	if err != nil {
		return err
	}
	if err := a.validateFunction(cb); err != nil {
		return err
	}
	_, err = a.run("ftruncate", a.plain(cb.Keep()), fd, n)
	return err
}

func (a *api) ftruncate(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, a.ftruncateWith(c.Argument(0), c.Argument(1), c.Argument(2))
}

func (a *api) truncateSync(c js.FunctionCall) (js.Value, error) {
	if c.Argument(0).IsNumber() {
		return a.ftruncateSync(c)
	}
	l := c.Argument(1)
	if l.IsUndefined() {
		l = a.val(0)
	}
	n, err := a.truncLen(l)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("truncate", nil, p, n)
	return js.Value{}, err
}

func (a *api) truncate(c js.FunctionCall) (js.Value, error) {
	if c.Argument(0).IsNumber() {
		return js.Value{}, a.ftruncateWith(c.Argument(0), c.Argument(1), c.Argument(2))
	}
	l, cb := c.Argument(1), c.Argument(2)
	if l.IsFunction() {
		cb, l = l, a.val(0)
	} else if l.IsUndefined() {
		l = a.val(0)
	}
	n, err := a.truncLen(l)
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("truncate", a.plain(cb.Keep()), p, n)
	return js.Value{}, err
}

func (a *api) chmodSync(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("chmod", nil, p, m)
	return js.Value{}, err
}

func (a *api) chmod(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	cb := c.Argument(2)
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("chmod", a.plain(cb.Keep()), p, m)
	return js.Value{}, err
}

func (a *api) fchmodSync(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("fchmod", nil, fd, m)
	return js.Value{}, err
}

func (a *api) fchmod(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	cb := c.Argument(2)
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("fchmod", a.plain(cb.Keep()), fd, m)
	return js.Value{}, err
}

func (a *api) chownOf(op string, c js.FunctionCall, withCb bool) (js.Value, error) {
	var done func(any, error) error
	if withCb {
		cb := c.Argument(3)
		if err := a.validateFunction(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	for i, name := range []string{"uid", "gid"} {
		if err := errors.ValidateIntegerIn(a.r, c.Argument(1+i), name, -1, kMaxUserId); err != nil {
			return js.Value{}, err
		}
	}
	_, err = a.run(op, done, p, c.Argument(1), c.Argument(2))
	return js.Value{}, err
}

func (a *api) chownSync(c js.FunctionCall) (js.Value, error)  { return a.chownOf("chown", c, false) }
func (a *api) chown(c js.FunctionCall) (js.Value, error)      { return a.chownOf("chown", c, true) }
func (a *api) lchownSync(c js.FunctionCall) (js.Value, error) { return a.chownOf("lchown", c, false) }
func (a *api) lchown(c js.FunctionCall) (js.Value, error)     { return a.chownOf("lchown", c, true) }

func (a *api) fchownOf(c js.FunctionCall, withCb bool) (js.Value, error) {
	for i, name := range []string{"uid", "gid"} {
		if err := errors.ValidateIntegerIn(a.r, c.Argument(1+i), name, -1, kMaxUserId); err != nil {
			return js.Value{}, err
		}
	}
	var done func(any, error) error
	if withCb {
		cb := c.Argument(3)
		if err := a.validateFunction(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("fchown", done, fd, c.Argument(1), c.Argument(2))
	return js.Value{}, err
}

func (a *api) fchownSync(c js.FunctionCall) (js.Value, error) { return a.fchownOf(c, false) }
func (a *api) fchown(c js.FunctionCall) (js.Value, error)     { return a.fchownOf(c, true) }

// oSymlink is O_SYMLINK where the system has it (macOS): lchmod exists only there.
func oSymlink() (int, bool) {
	for _, f := range openFlags {
		if f.name == "O_SYMLINK" {
			return f.value, true
		}
	}
	return 0, false
}

func (a *api) lchmodSync(c js.FunctionCall) (js.Value, error) {
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	sym, _ := oSymlink()
	_, err = a.run("lchmod", nil, p, sym, m)
	return js.Value{}, err
}

func (a *api) lchmod(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	sym, _ := oSymlink()
	_, err = a.run("lchmod", a.plain(cb.Keep()), p, sym, m)
	return js.Value{}, err
}

func (a *api) utimesSync(c js.FunctionCall) (js.Value, error) { return a.utimesOf("utimes", c, false) }
func (a *api) utimes(c js.FunctionCall) (js.Value, error)     { return a.utimesOf("utimes", c, true) }
func (a *api) lutimesSync(c js.FunctionCall) (js.Value, error) {
	return a.utimesOf("lutimes", c, false)
}
func (a *api) lutimes(c js.FunctionCall) (js.Value, error) { return a.utimesOf("lutimes", c, true) }

// utimesOf is utimes or lutimes: the callback, the path, then the two times.
func (a *api) utimesOf(op string, c js.FunctionCall, withCb bool) (js.Value, error) {
	var done func(any, error) error
	if withCb {
		cb := c.Argument(3)
		if err := a.validateFunction(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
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
	_, err = a.run(op, done, p, at, mt)
	return js.Value{}, err
}

func (a *api) futimesSync(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	at, err := a.toUnixTimestamp(c.Argument(1), "atime")
	if err != nil {
		return js.Value{}, err
	}
	mt, err := a.toUnixTimestamp(c.Argument(2), "mtime")
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("futimes", nil, fd, at, mt)
	return js.Value{}, err
}

func (a *api) futimes(c js.FunctionCall) (js.Value, error) {
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	at, err := a.toUnixTimestamp(c.Argument(1), "atime")
	if err != nil {
		return js.Value{}, err
	}
	mt, err := a.toUnixTimestamp(c.Argument(2), "mtime")
	if err != nil {
		return js.Value{}, err
	}
	cb := c.Argument(3)
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("futimes", a.plain(cb.Keep()), fd, at, mt)
	return js.Value{}, err
}

func (a *api) symlinkSync(c js.FunctionCall) (js.Value, error) {
	typ := c.Argument(2)
	if !typ.IsNullish() {
		if err := errors.ValidateString(a.r, typ, "type"); err != nil {
			return js.Value{}, err
		}
	}
	target, err := a.validatedPath(c.Argument(0), "target")
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.path(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("symlink", nil, target, p, typ)
	return js.Value{}, err
}

func (a *api) symlink(c js.FunctionCall) (js.Value, error) {
	typ, cb := c.Argument(2), c.Argument(3)
	if typ.IsFunction() {
		cb, typ = typ, js.Value{}
	} else if !typ.IsNullish() {
		if err := errors.ValidateString(a.r, typ, "type"); err != nil {
			return js.Value{}, err
		}
	}
	if err := a.validateFunction(cb); err != nil {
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
	_, err = a.run("symlink", a.plain(cb.Keep()), target, p, typ)
	return js.Value{}, err
}

// js is the binding's argument for t.
func (t pathOrFd) js(a *api) js.Value {
	if t.isFd {
		return a.val(t.fd)
	}
	return a.val(t.path)
}
