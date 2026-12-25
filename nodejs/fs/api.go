package fs

import (
	stderrors "errors"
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
	fr                               []js.FrameSite
	captureStackTrace                js.Value
	req                              js.Value // the receiver of a callback's oncomplete frame
	rfContext                        js.Value // the receiver of ReadFileContext's frames
	realpathCacheKey                 js.Value // internal/fs/utils' Symbol('realpathCacheKey')

	rmdirWarnChecked, rmdirWarned, templateWarned bool
	truncateWarned                                bool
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
	return a.b.run(name, a.vals(args), done)
}

func (a *api) vals(args []any) []js.Value {
	vals := make([]js.Value, len(args))
	for i, x := range args {
		if v, ok := x.(js.Value); ok {
			vals[i] = v
		} else {
			vals[i] = a.val(x)
		}
	}
	return vals
}

// runFailing runs binding op name in place, as one that does the work of several of node's calls: a
// failure is thrown from within the frames frames runs its throw in, those of the call that failed.
//
// With --trace-sync-io, each of node's calls it makes is traced from within the frames frames runs
// a failure of that call in, given the call's syncCall.
func (a *api) runFailing(name string, frames func(fail error, throw func() error) error, args ...any) (any, error) {
	var trace func(error)
	if loop := a.b.syncTracing(); loop != nil {
		trace = func(call error) {
			frames(call, func() error {
				loop.PrintSyncTrace()
				return nil
			})
		}
	}
	res, fail, err := a.b.runRaw(name, a.vals(args), trace)
	if err != nil {
		return nil, err
	}
	if fail != nil {
		return nil, frames(fail, func() error { return errors.Throw(jsError(a.r, fail)) })
	}
	return res, nil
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

// then calls cb(err) on a failure, else cb(null, values...), as makeCallback's callback runs.
func (a *api) then(cb js.Value, values func(res any) ([]js.Value, error)) func(any, error) error {
	return a.thenAt(viaCallback, cb, values)
}

// thenAt is then with cb run under at's frames.
func (a *api) thenAt(at outcome, cb js.Value, values func(res any) ([]js.Value, error)) func(any, error) error {
	return a.thenUnder(func(werr error) cbFrames {
		if werr != nil {
			return at.err
		}
		return at.ok
	}, cb, values)
}

// thenUnder is then with cb run under the frames of the operation's failure, or of none.
func (a *api) thenUnder(frames func(werr error) cbFrames, cb js.Value, values func(res any) ([]js.Value, error)) func(any, error) error {
	return func(res any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return a.complete(frames(werr), cb, e)
		}
		vs, err := values(res)
		if err != nil {
			return err
		}
		return a.complete(frames(nil), cb, append([]js.Value{a.null()}, vs...)...)
	}
}

// plainUnder is plain with cb run under frames.
func (a *api) plainUnder(frames func(werr error) cbFrames, cb js.Value) func(any, error) error {
	return a.thenUnder(frames, cb, func(res any) ([]js.Value, error) {
		if res == nil {
			return nil, nil
		}
		v, err := a.b.toJS(res)
		return []js.Value{v}, err
	})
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

// readFileSync is node's: UTF-8 is its readFileUtf8 (an int32 as the fd it is, the flags always), in
// one binding call; else an fd is checked by the binding's fstat and read with no flags, a path
// opened by openSync with options.flag. That read is one binding call too, which fails in the frames
// of node's call that would have failed.
func (a *api) readFileSync(c js.FunctionCall) (js.Value, error) {
	a.at(sReadFileSyncOptions)
	options, err := a.getOptions(c.Argument(1), a.options("flag", "r"))
	if err != nil {
		return js.Value{}, err
	}
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	path := c.Argument(0)
	var res any
	if isUTF8Name(enc) {
		t, err := a.int32Target(path, sReadFileSyncIsInt32, sReadFileSyncPath)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sReadFileSyncFlags)
		flags, err := a.readFileFlags(options, "flags")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sReadFileSyncUtf8)
		if res, err = a.run("readFile", nil, t.js(a), flags, true); err != nil {
			return js.Value{}, err
		}
	} else {
		a.at(sReadFileSyncIsFd)
		isFd, err := a.isFd(path)
		if err != nil {
			return js.Value{}, err
		}
		var t pathOrFd
		var flags int
		if isFd {
			a.at(sReadFileSyncStat)
			fd, err := inV(a, sTryStatSync, js.Value{}, func() (int, error) { return a.bindingFd(path) })
			if err != nil {
				return js.Value{}, err
			}
			t = pathOrFd{fd: fd, isFd: true}
		} else {
			a.at(sReadFileSyncOpen)
			if err := a.in(sOpenSyncPath, a.exports, func() error {
				p, err := a.validatedPath(path, "path")
				if err != nil {
					return err
				}
				a.at(sOpenSyncFlags)
				flags, err = a.readFileFlags(options, "flags")
				t = pathOrFd{path: p}
				return err
			}); err != nil {
				return js.Value{}, err
			}
		}
		res, err = a.runFailing("readFile", a.readFileSyncFailed, t.js(a), flags, false)
		if err != nil {
			return js.Value{}, err
		}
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

// readFileSyncFailed throws fail, readFileSync's read failing, from the frames of node's call that
// failed: openSync's open, tryStatSync's fstat, tryCreateBuffer's size check or a read of
// tryReadSync, in its loop of the file's size or of 8 KiB chunks.
func (a *api) readFileSyncFailed(fail error, throw func() error) error {
	var ce *codedError
	var sized sizedReadError
	switch {
	case failedIn(fail, "open"):
		a.at(sReadFileSyncOpen)
		return a.in(sOpenSync, a.exports, throw)
	case failedIn(fail, "fstat"):
		a.at(sReadFileSyncStat)
		return a.in(sTryStatSync, js.Value{}, throw)
	case failedIn(fail, "close"):
		a.at(sReadFileSyncClose)
		return a.in(sCloseSync, a.exports, throw)
	case failedIn(fail, "closeBuffer"):
		a.at(sReadFileSyncBuffer)
		return a.in(sTryCreateBufferClose, js.Value{}, func() error { return a.in(sCloseSync, a.exports, throw) })
	case stderrors.As(fail, &ce):
		a.at(sReadFileSyncBuffer)
		return a.in(sTryCreateBuffer, js.Value{}, throw)
	case stderrors.As(fail, &sized):
		a.at(sReadFileSyncReadSized)
	default:
		a.at(sReadFileSyncReadChunks)
	}
	if failedIn(fail, "closeRead") || failedIn(sized.error, "closeRead") {
		return a.in(sTryReadSyncClose, js.Value{}, func() error { return a.in(sCloseSync, a.exports, throw) })
	}
	return a.in(sTryReadSync, js.Value{}, func() error { return a.in(sReadSync, a.exports, throw) })
}

// readFile is node's: an fd is read from a tick (one out of range throws there), a path after the
// signal, options.flag and the path are checked; an open or fstat failure is the callback's, and
// then a signal aborted meanwhile.
func (a *api) readFile(c js.FunctionCall) (js.Value, error) {
	cb, err := a.maybeCallback(or(c.Argument(2), c.Argument(1)))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sReadFileOptions)
	options, err := a.getOptions(c.Argument(1), a.options("flag", "r"))
	if err != nil {
		return js.Value{}, err
	}
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	path := c.Argument(0)
	a.at(sReadFileIsFd)
	isFd, err := a.isFd(path)
	if err != nil {
		return js.Value{}, err
	}
	signal, err := options.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	cb, enc, signal = cb.Keep(), enc.Keep(), signal.Keep()
	if isFd {
		return js.Value{}, a.readFileFd(path, signal, enc, cb)
	}
	a.at(sReadFileAborted)
	if ab, err := a.checkAborted(signal, cb); err != nil || ab {
		return js.Value{}, err
	}
	a.at(sReadFileFlags)
	flags, err := a.readFileFlags(options, "options.flag")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sReadFilePath)
	p, err := a.validatedPath(path, "path")
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("readFile", func(res any, werr error) error {
		if failedIn(werr, "open") {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return a.complete(cbFrames{oncomplete: sReadFileAfterOpen}, cb, e)
		}
		if !failedIn(werr, "fstat") && !signal.IsNullish() {
			if ab, err := a.aborted(signal); err != nil || ab {
				if err != nil {
					return err
				}
				return a.readFileAborted(signal, cb)
			}
		}
		req, err := a.reqObject()
		if err != nil {
			return err
		}
		var e js.Value
		if werr != nil {
			if e, err = a.readFileError(req, werr); err != nil {
				return err
			}
		}
		return a.in(sReadFileAfterCloseErr, req, func() error {
			if werr != nil {
				return call(cb, e)
			}
			return a.readFileData(res, enc, cb, closedReq)
		})
	}, a.val(p), flags, false)
	return js.Value{}, err
}

// readFileError is what readFile failed with, node's ERR_FS_FILE_TOO_LARGE made in fstat's oncomplete.
func (a *api) readFileError(req js.Value, werr error) (js.Value, error) {
	var ce *codedError
	if !stderrors.As(werr, &ce) {
		return a.errValue(werr)
	}
	return inV(a, sReadFileTooLarge, req, func() (js.Value, error) { return a.errValue(werr) })
}

// readFileFd is readFile of a user's fd, node's from a tick: its fstat (which throws an fd out of
// range), then, unless the signal is aborted by then, the read. ReadFileContext does not close the
// fd, and calls readFileAfterClose on a tick with no error: so cb gets nothing for a read failed or
// aborted, and what Buffer.concat(null) throws when the fstat failed.
func (a *api) readFileFd(path, signal, enc, cb js.Value) error {
	fd, _ := path.ToInt32()
	done := func(res any, werr error) error {
		statFailed := failedIn(werr, "fstat")
		if werr != nil {
			res = []byte{}
		}
		tick, err := a.r.NewScopedFunction("tick", func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.in(sReadFileTick, js.Value{}, func() error {
				if !statFailed {
					return a.in(sReadFileAfterCloseFd, a.emptyObject, func() error {
						return a.readFileData(res, enc, cb, closedFd)
					})
				}
				return a.in(sReadFileAfterCloseFdConcat, a.emptyObject, func() error {
					_, err := a.fh.bufferConcat.Call(a.fh.bufferCtor, a.null(), a.val(0))
					var ex *js.Exception
					if !stderrors.As(err, &ex) {
						return err
					}
					a.at(closedFd.caught)
					return call(cb, ex.Value())
				})
			})
		})
		if err != nil {
			return err
		}
		return a.nextTick(tick, a.emptyObject)
	}
	read := func() error {
		_, err := a.run("readFile", done, a.val(int(fd)), 0, false)
		return err
	}
	tick, err := a.r.NewScopedFunction("tick", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.in(sReadFileUserFd, js.Value{}, func() error {
			return a.in(sReadFileAfterOpenFstat, a.emptyObject, func() error {
				if _, err := a.bindingFd(a.val(fd)); err != nil {
					return err
				}
				if signal.IsNullish() {
					return read()
				}
				_, err := a.run("fstat", func(_ any, werr error) error {
					if werr != nil {
						return done(nil, werr)
					}
					if ab, err := a.aborted(signal); err != nil || ab {
						if err != nil {
							return err
						}
						return done(nil, errAborted)
					}
					return read()
				}, int(fd))
				return err
			})
		})
	})
	if err != nil {
		return err
	}
	return a.nextTick(tick, a.emptyObject)
}

// errAborted is a read of readFile's not made, its signal aborted.
var errAborted = stderrors.New("aborted")

// readFileAborted is readFile's callback getting the AbortError that ReadFileContext's read makes,
// from fstat's oncomplete, once the signal is aborted, from readFileAfterClose, the file closed.
func (a *api) readFileAborted(signal, cb js.Value) error {
	req, err := a.reqObject()
	if err != nil {
		return err
	}
	ctx, err := a.readFileContext()
	if err != nil {
		return err
	}
	e, err := inV(a, sReadFileAfterStat, req, func() (js.Value, error) {
		return inV(a, sReadFileContextAbort, ctx, func() (js.Value, error) { return a.abortError(signal) })
	})
	if err != nil {
		return err
	}
	return a.complete(cbFrames{oncomplete: sReadFileAfterCloseErr}, cb, e)
}

// closedSites are where readFileAfterClose encodes what was read, calls cb with what that threw, and
// with the data; as an FSReqCallback's oncomplete (closedReq) or called by a tick (closedFd).
type closedSites struct{ encode, caught, done fsite }

var (
	closedReq = closedSites{sReadFileAfterCloseEncode, sReadFileAfterCloseCaught, sReadFileAfterClose}
	closedFd  = closedSites{sReadFileAfterCloseFdEncode, sReadFileAfterCloseFdCaught, sReadFileAfterCloseFd}
)

// readFileData is readFileAfterClose calling cb with what was read, encoded, or with what encoding
// threw.
func (a *api) readFileData(res any, enc, cb js.Value, at closedSites) error {
	buf, err := a.b.toJS(res)
	if err != nil {
		return err
	}
	a.at(at.encode)
	data, err := a.encodeData(buf, enc)
	var ex *js.Exception
	switch {
	case stderrors.As(err, &ex):
		a.at(at.caught)
		return call(cb, ex.Value())
	case err != nil:
		return err
	}
	a.at(at.done)
	return call(cb, a.null(), data)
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

// openArgs are fs.open's and openSync's checks of the path, flags and mode, in their orders and in
// their frames: open parses the mode before the flags, openSync after.
func (a *api) openArgs(path, flag, mode js.Value, async bool) (p string, flags, perm int, err error) {
	if async {
		a.at(sOpenPath)
	} else {
		a.at(sOpenSyncPath)
	}
	if p, err = a.validatedPath(path, "path"); err != nil {
		return
	}
	if async {
		a.at(sOpenMode)
		if perm, err = a.parseFileMode(mode, "mode", 0o666, true); err != nil {
			return
		}
		a.at(sOpenFlags)
		flags, err = a.stringToFlags(flag, "flags")
		return
	}
	a.at(sOpenSyncFlags)
	if flags, err = a.stringToFlags(flag, "flags"); err != nil {
		return
	}
	a.at(sOpenSyncMode)
	perm, err = a.parseFileMode(mode, "mode", 0o666, true)
	return
}

// writeFileSyncWith is node's writeFileSync once its options are made: a string in UTF-8 goes to its
// C++ fast path, which takes an int32 as the fd it is and checks the flags and the mode whatever the
// target (and does not flush); anything else is a buffer written to an fd, checked by writeSync when
// there is something to write, or to the path opened by openSync. That write is one binding call,
// which fails in the frames of node's call that would have failed.
func (a *api) writeFileSyncWith(path, data, options js.Value) error {
	a.at(sWriteFileSyncFlush)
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
		t, err := a.int32Target(path, sWriteFileSyncIsInt32, sWriteFileSyncPath)
		if err != nil {
			return err
		}
		a.at(sWriteFileSyncFlags)
		flags, err := a.stringToFlags(flag, "flags")
		if err != nil {
			return err
		}
		a.at(sWriteFileSyncMode)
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
		a.at(sWriteFileSyncUtf8)
		_, err = a.run("writeFile", nil, t.js(a), d, flags, perm, false)
		return err
	}
	a.at(sWriteFileSyncData)
	d, err := a.dataBuffer(data, options)
	if err != nil {
		return err
	}
	a.at(sWriteFileSyncIsFd)
	isFd, err := a.isFd(path)
	if err != nil {
		return err
	}
	if isFd {
		_, _, n, _ := a.r.ViewInfo(d)
		var fd int
		switch {
		case n > 0:
			a.at(sWriteFileSyncWrite)
			fd, err = inV(a, sWriteSyncFd, a.exports, func() (int, error) { return a.fd(path) })
		case flush:
			a.at(sWriteFileSyncFsync)
			fd, err = inV(a, sFsyncSync, a.exports, func() (int, error) { return a.bindingFd(path) })
		default:
			return nil
		}
		if err != nil {
			return err
		}
		_, err = a.runFailing("writeFile", a.writeFileSyncFailed, fd, d, 0, 0, flush)
		return err
	}
	a.at(sWriteFileSyncOpen)
	var p string
	var flags, perm int
	mode, err := options.Get("mode")
	if err != nil {
		return err
	}
	if err := a.in(sOpenSyncPath, a.exports, func() (err error) {
		p, flags, perm, err = a.openArgs(path, flag, mode, false)
		return err
	}); err != nil {
		return err
	}
	_, err = a.runFailing("writeFile", a.writeFileSyncFailed, p, d, flags, perm, flush)
	return err
}

// writeFileSyncFailed throws fail, writeFileSync's write of a buffer failing, from the frames of
// node's call that failed: openSync's open, writeSync's write or fsyncSync's fsync.
func (a *api) writeFileSyncFailed(fail error, throw func() error) error {
	switch {
	case failedIn(fail, "open"):
		a.at(sWriteFileSyncOpen)
		return a.in(sOpenSync, a.exports, throw)
	case failedIn(fail, "fsync"):
		a.at(sWriteFileSyncFsync)
		return a.in(sFsyncSync, a.exports, throw)
	case failedIn(fail, "close"):
		a.at(sWriteFileSyncClose)
		return a.in(sCloseSync, a.exports, throw)
	}
	a.at(sWriteFileSyncWrite)
	if isSyncCall(fail) {
		return a.in(sWriteSyncBuffer, a.exports, throw)
	}
	return a.in(sWriteSync, a.exports, throw)
}

func (a *api) writeFileSync(c js.FunctionCall) (js.Value, error) {
	a.at(sWriteFileSyncOptions)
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
	a.at(sWriteFileFlush)
	flush, err := a.flushOption(options)
	if err != nil {
		return err
	}
	a.at(sWriteFileData)
	d, err := a.dataBuffer(data, options)
	if err != nil {
		return err
	}
	a.at(sWriteFileIsFd)
	isFd, err := a.isFd(path)
	if err != nil {
		return err
	}
	signal, err := options.Get("signal")
	if err != nil {
		return err
	}
	if isFd {
		a.at(sWriteFileWriteAll)
		return a.in(sWriteAllAborted, js.Value{}, func() error {
			if ab, err := a.userFdAborted(signal, cb); err != nil || ab {
				return err
			}
			a.at(sWriteAllWrite)
			fd, err := inV(a, sWriteFd, a.exports, func() (int, error) { return a.fd(path) })
			if err != nil {
				return err
			}
			_, err = a.run("writeFile", a.plainUnder(func(werr error) cbFrames {
				switch {
				case failedIn(werr, "fsync"):
					return cbFrames{sOncomplete, []fsite{sWriteAllSyncFailed}}
				case werr != nil:
					return cbFrames{sWriteWrapper, []fsite{sWriteAllWriteFailed}}
				case flush:
					return cbFrames{sOncomplete, []fsite{sWriteAllSynced}}
				}
				return cbFrames{sWriteWrapper, []fsite{sWriteAllWritten}}
			}, cb.Keep()), fd, d, 0, 0, flush)
			return err
		})
	}
	a.at(sWriteFileAborted)
	if ab, err := a.checkAborted(signal, cb); err != nil || ab {
		return err
	}
	mode, err := options.Get("mode")
	if err != nil {
		return err
	}
	a.at(sWriteFileOpen)
	var p string
	var flags, perm int
	err = a.in(sOpenPath, a.exports, func() (err error) {
		p, flags, perm, err = a.openArgs(path, flag, mode, true)
		return err
	})
	if err != nil {
		return err
	}
	if signal.IsNullish() {
		_, err = a.run("writeFile", a.plainUnder(writtenToPath, cb.Keep()), p, d, flags, perm, flush)
		return err
	}
	return a.writeAborting(p, d.Keep(), flags, perm, flush, cb.Keep(), signal.Keep())
}

// writtenToPath are the frames writeFile's callback runs under for a path: those of fs.open's
// callback when the open failed, else of fs.close's, the file closed (by writeAll's callbacks when the
// write or the sync failed).
func writtenToPath(werr error) cbFrames {
	switch {
	case failedIn(werr, "open"):
		return cbFrames{sOncomplete, []fsite{sWriteFileOpenFailed}}
	case failedIn(werr, "fsync"):
		return cbFrames{sOncomplete, []fsite{sWriteAllSyncClosed}}
	case werr != nil:
		return cbFrames{sOncomplete, []fsite{sWriteAllWriteClosed}}
	}
	return madeCallback
}

// writeAborting is writeFile to path under a signal: open, then (the signal not aborted, in open's
// callback's writeAll) write and close, the callback getting the first failure, aggregated with
// close's, under the frames of the callback that closed.
func (a *api) writeAborting(path string, data js.Value, flags, perm int, flush bool, cb, signal js.Value) error {
	closed := func(fd any, failure js.Value, under cbFrames) error {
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
			return a.complete(under, cb, e)
		}, fd)
		return err
	}
	_, err := a.run("open", func(fd any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return a.complete(writtenToPath(werr), cb, e)
		}
		abortErr, err := a.writeAllAborted(signal)
		if err != nil {
			return err
		}
		if !abortErr.IsUndefined() {
			return closed(fd, abortErr, cbFrames{sOncomplete, []fsite{sWriteAllAbortClosed}})
		}
		_, err = a.run("writeFile", func(_ any, werr error) error {
			var failure js.Value
			if werr != nil {
				var err error
				if failure, err = a.errValue(werr); err != nil {
					return err
				}
			}
			return closed(fd, failure, writtenToPath(werr))
		}, fd, data, 0, 0, flush)
		return err
	}, path, flags, perm)
	return err
}

// writeAllAborted is writeAll's check of the signal in open's callback, under its frames: the
// AbortError it makes when signal is aborted, else undefined.
func (a *api) writeAllAborted(signal js.Value) (js.Value, error) {
	req, err := a.reqObject()
	if err != nil {
		return js.Value{}, err
	}
	return inV(a, sOncomplete, req, func() (js.Value, error) {
		return inV(a, sWriteFileOpened, js.Value{}, func() (js.Value, error) {
			return inV(a, sWriteAllAborted, js.Value{}, func() (js.Value, error) {
				if ab, err := a.aborted(signal); err != nil || !ab {
					return js.Value{}, err
				}
				a.at(sWriteAllAbortError)
				return a.abortError(signal)
			})
		})
	})
}

// userFdAborted is writeAll's check of the signal for a user's fd, in writeAll's frame: when signal
// is aborted, callback gets an AbortError, at once.
func (a *api) userFdAborted(signal, cb js.Value) (bool, error) {
	if ab, err := a.aborted(signal); err != nil || !ab {
		return false, err
	}
	a.at(sWriteAllAbortError)
	e, err := a.abortError(signal)
	if err != nil {
		return true, err
	}
	a.at(sWriteAllAbortCallback)
	return true, call(cb, e)
}

func (a *api) writeFile(c js.FunctionCall) (js.Value, error) {
	cb, err := a.maybeCallback(or(c.Argument(3), c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sWriteFileOptions)
	options, err := a.writeOptions(c.Argument(2), "w")
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.writeFileWith(c.Argument(0), c.Argument(1), options, cb)
}

// appendOptions are appendFile's and appendFileSync's options, made with getOptions at options and
// with the flag "a" for an fd, checked by isFd at isFd.
func (a *api) appendOptions(path, options js.Value, getOptions, isFd fsite) (js.Value, error) {
	a.at(getOptions)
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
		a.at(isFd)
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
	o, err := a.appendOptions(c.Argument(0), c.Argument(2), sAppendFileSyncOptions, sAppendFileSyncIsFd)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sAppendFileSyncWrite)
	return js.Value{}, a.in(sWriteFileSyncOptions, a.exports, func() error {
		o, err := a.writeOptions(o, "w")
		if err != nil {
			return err
		}
		return a.writeFileSyncWith(c.Argument(0), c.Argument(1), o)
	})
}

func (a *api) appendFile(c js.FunctionCall) (js.Value, error) {
	cb, err := a.maybeCallback(or(c.Argument(3), c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	o, err := a.appendOptions(c.Argument(0), c.Argument(2), sAppendFileOptions, sAppendFileIsFd)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sAppendFileWrite)
	return js.Value{}, a.in(sWriteFileOptions, a.exports, func() error {
		o, err := a.writeOptions(o, "w")
		if err != nil {
			return err
		}
		return a.writeFileWith(c.Argument(0), c.Argument(1), o, cb)
	})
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
	a.at(sExistsSync)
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
		return js.Value{}, a.complete(cbFrames{calls: []fsite{sSuppressedCallback}}, cb, a.val(!sc.Argument(0).ToBoolean()))
	})
	if err != nil {
		return js.Value{}, err
	}
	a.at(sExistsAccess)
	err = a.in(sAccessPath, a.exports, func() error { return a.accessWith(c.Argument(0), a.val(0), suppressed) })
	if err != nil {
		if _, ok := err.(*js.Exception); ok {
			a.at(sExistsFalse)
			return js.Value{}, call(cb, a.val(false))
		}
		return js.Value{}, err
	}
	return js.Value{}, nil
}

func (a *api) accessSync(c js.FunctionCall) (js.Value, error) {
	a.at(sAccessSyncPath)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sAccessSync)
	mode, err := a.validMode(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("access", nil, p, mode)
	return js.Value{}, err
}

// accessWith is access in its frame: the path, makeCallback, then the binding checks the mode.
func (a *api) accessWith(path, mode, cb js.Value) error {
	if mode.IsFunction() {
		cb, mode = mode, a.val(0)
	}
	a.at(sAccessPath)
	p, err := a.path(path)
	if err != nil {
		return err
	}
	a.at(sAccessCallback)
	if err := a.makeCallback(cb); err != nil {
		return err
	}
	a.at(sAccess)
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

// statSyncSites are statSync's or lstatSync's calls: getValidatedPath, the read of options.bigint
// and the binding's stat.
type statSyncSites struct{ path, bigint, stat fsite }

var (
	statSyncAt  = statSyncSites{sStatSyncPath, sStatSyncBigint, sStatSync}
	lstatSyncAt = statSyncSites{sLstatSyncPath, sLstatSyncBigint, sLstatSync}
)

// statSyncOf is statSync or lstatSync: the path, options.bigint, then options.throwIfNoEntry, which
// only false turns off.
func (a *api) statSyncOf(op string, at statSyncSites, c js.FunctionCall) (js.Value, error) {
	options := c.Argument(1)
	a.at(at.path)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(at.bigint)
	big, err := a.bigintOpt(options)
	if err != nil {
		return js.Value{}, err
	}
	a.at(at.stat)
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

func (a *api) statSync(c js.FunctionCall) (js.Value, error) {
	return a.statSyncOf("stat", statSyncAt, c)
}

func (a *api) lstatSync(c js.FunctionCall) (js.Value, error) {
	return a.statSyncOf("lstat", lstatSyncAt, c)
}

// fstatSync reads options.bigint before the binding checks the fd.
func (a *api) fstatSync(c js.FunctionCall) (js.Value, error) {
	a.at(sFstatSyncBigint)
	big, err := a.bigintOpt(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sFstatSync)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	res, err := a.run("fstat", nil, fd)
	if err != nil {
		return js.Value{}, err
	}
	return a.newStats(res.(statVals), big)
}

// statSites are the calls of stat, lstat and fstat: makeStatsCallback, getValidatedPath (lstat's
// before options.bigint is read, stat's after, none for fstat), the read of options.bigint and the
// binding's operation (which checks fstat's fd).
type statSites struct{ callback, pathFirst, bigint, pathAfter, op fsite }

var (
	statAt  = statSites{sStatCallback, 0, sStatBigint, sStatPath, sStat}
	lstatAt = statSites{sLstatCallback, sLstatPath, sLstatBigint, 0, sLstat}
	fstatAt = statSites{sFstatCallback, 0, sFstatBigint, 0, sFstat}
)

func (a *api) statOf(op string, c js.FunctionCall, at statSites) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, a.emptyObject
	}
	a.at(at.callback)
	if err := a.makeStatsCallback(cb); err != nil {
		return js.Value{}, err
	}
	var p string
	path := func(s fsite) (err error) {
		a.at(s)
		p, err = a.path(c.Argument(0))
		return err
	}
	if at.pathFirst != 0 {
		if err := path(at.pathFirst); err != nil {
			return js.Value{}, err
		}
	}
	a.at(at.bigint)
	big, err := a.bigintOpt(options)
	if err != nil {
		return js.Value{}, err
	}
	done := a.thenAt(viaStats, cb.Keep(), func(res any) ([]js.Value, error) {
		s, err := a.newStats(res.(statVals), big)
		return []js.Value{s}, err
	})
	if op == "fstat" {
		a.at(at.op)
		fd, err := a.bindingFd(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		_, err = a.run(op, done, fd)
		return js.Value{}, err
	}
	if at.pathAfter != 0 {
		if err := path(at.pathAfter); err != nil {
			return js.Value{}, err
		}
	}
	a.at(at.op)
	_, err = a.run(op, done, p, true)
	return js.Value{}, err
}

func (a *api) stat(c js.FunctionCall) (js.Value, error)  { return a.statOf("stat", c, statAt) }
func (a *api) lstat(c js.FunctionCall) (js.Value, error) { return a.statOf("lstat", c, lstatAt) }
func (a *api) fstat(c js.FunctionCall) (js.Value, error) { return a.statOf("fstat", c, fstatAt) }

func (a *api) statfsSync(c js.FunctionCall) (js.Value, error) {
	a.at(sStatfsSyncPath)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sStatfsSyncBigint)
	big, err := a.bigintOpt(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sStatfsSync)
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
	a.at(sStatfsPath)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sStatfsBigint)
	big, err := a.bigintOpt(options)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sStatfs)
	_, err = a.run("statfs", a.thenAt(viaStatfs, cb.Keep(), func(res any) ([]js.Value, error) {
		s, err := a.newStatFs(res.([]float64), big)
		return []js.Value{s}, err
	}), p)
	return js.Value{}, err
}

// ── readdir / mkdir / rm / rmdir / unlink / rename / copyFile ───────────────────────────────────

// readdirSites are readdir's or readdirSync's calls: getOptions, getValidatedPath and the check of
// options.recursive.
type readdirSites struct{ options, path, recursive fsite }

var (
	readdirAt     = readdirSites{sReaddirOptions, sReaddirPath, sReaddirRecursive}
	readdirSyncAt = readdirSites{sReaddirSyncOptions, sReaddirSyncPath, sReaddirSyncRecursive}
)

func (a *api) readdirArgs(path, options js.Value, at readdirSites) (string, js.Value, bool, bool, error) {
	a.at(at.options)
	o, err := a.getOptions(options, nil)
	if err != nil {
		return "", js.Value{}, false, false, err
	}
	a.at(at.path)
	p, err := a.path(path)
	if err != nil {
		return "", js.Value{}, false, false, err
	}
	rec, err := o.Get("recursive")
	if err != nil {
		return "", js.Value{}, false, false, err
	}
	if !rec.IsNullish() {
		a.at(at.recursive)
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

// readdirSync reads a tree in one binding call, which fails in the frames of node's readdirSyncRecursive
// reading the directory that failed.
func (a *api) readdirSync(c js.FunctionCall) (js.Value, error) {
	p, o, types, rec, err := a.readdirArgs(c.Argument(0), c.Argument(1), readdirSyncAt)
	if err != nil {
		return js.Value{}, err
	}
	var res any
	if rec {
		res, err = a.runFailing("readdir", func(_ error, throw func() error) error {
			a.at(sReaddirSyncTree)
			return a.in(sReaddirSyncTreeRead, js.Value{}, func() error { return a.in(sReaddirSyncTreeReaddir, js.Value{}, throw) })
		}, p, types, rec)
	} else {
		a.at(sReaddirSync)
		res, err = a.run("readdir", nil, p, types, rec)
	}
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
	a.at(sReaddirCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	p, o, types, rec, err := a.readdirArgs(c.Argument(0), c.Argument(1), readdirAt)
	if err != nil {
		return js.Value{}, err
	}
	o = o.Keep()
	at := viaCallback
	switch {
	case rec:
		at = viaRecursive
	case types:
		at = viaFileTypes
	}
	_, err = a.run("readdir", a.thenAt(at, cb.Keep(), func(res any) ([]js.Value, error) {
		v, err := a.readdirResult(res, o)
		return []js.Value{v}, err
	}), p, types, rec)
	return js.Value{}, err
}

// mkdirSites are mkdir's or mkdirSync's calls: parseFileMode of a mode given as options, the check of
// options.recursive, parseFileMode of options.mode, and getValidatedPath.
type mkdirSites struct{ mode, recursive, modeOption, path fsite }

var (
	mkdirAt     = mkdirSites{sMkdirMode, sMkdirRecursive, sMkdirModeOpt, sMkdirPath}
	mkdirSyncAt = mkdirSites{sMkdirSyncMode, sMkdirSyncRecursive, sMkdirSyncModeOpt, sMkdirSyncPath}
)

// mkdirOptions are mkdir's mode and recursive: options itself as a mode, or its recursive, checked as
// it is read, and its mode.
func (a *api) mkdirOptions(options js.Value, at mkdirSites) (int, bool, error) {
	mode := 0o777
	var err error
	switch {
	case options.IsNumber() || options.IsString():
		a.at(at.mode)
		mode, err = a.parseFileMode(options, "mode", 0, false)
		return mode, false, err
	case !options.ToBoolean():
		return mode, false, nil
	}
	rec, err := options.Get("recursive")
	if err != nil {
		return 0, false, err
	}
	if !rec.IsUndefined() {
		a.at(at.recursive)
		if err := errors.ValidateBoolean(a.r, rec, "options.recursive"); err != nil {
			return 0, false, err
		}
	}
	m, err := options.Get("mode")
	if err != nil {
		return 0, false, err
	}
	if !m.IsUndefined() {
		a.at(at.modeOption)
		if mode, err = a.parseFileMode(m, "options.mode", 0, false); err != nil {
			return 0, false, err
		}
	}
	return mode, rec.ToBoolean(), nil
}

func (a *api) mkdirSync(c js.FunctionCall) (js.Value, error) {
	mode, rec, err := a.mkdirOptions(c.Argument(1), mkdirSyncAt)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sMkdirSyncPath)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sMkdirSync)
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
	mode, rec, err := a.mkdirOptions(options, mkdirAt)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sMkdirCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	a.at(sMkdirPath)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("mkdir", a.plain(cb.Keep()), p, mode, rec)
	return js.Value{}, err
}

// rmOptions are rm's options, and a recursive rmdir's: how many times a removal that failed with one
// of the errors node retries is tried again, and the delay that grows by retryDelay (ms) before each.
type rmOptions struct {
	recursive, force       bool
	maxRetries, retryDelay int
}

// rmdirOptions is validateRmdirOptions(options, defaults) (rm adds force).
func (a *api) rmdirOptions(options js.Value, rm bool) (rmOptions, error) {
	defaults := a.options("retryDelay", 100, "maxRetries", 0, "recursive", false)
	if rm {
		defaults = a.options("recursive", false, "force", false, "retryDelay", 100, "maxRetries", 0)
	}
	o, err := defaults()
	if err != nil {
		return rmOptions{}, err
	}
	if !options.IsUndefined() {
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return rmOptions{}, err
		}
		if o, err = a.spread(o, options); err != nil {
			return rmOptions{}, err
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
		return rmOptions{}, err
	}
	if err := errors.ValidateBoolean(a.r, rec, "options.recursive"); err != nil {
		return rmOptions{}, err
	}
	delay := get("retryDelay")
	if err := errors.ValidateInt32(a.r, delay, "options.retryDelay", 0, math.MaxInt32); err != nil {
		return rmOptions{}, err
	}
	retries := get("maxRetries")
	if err := errors.ValidateUint32(a.r, retries, "options.maxRetries", false); err != nil {
		return rmOptions{}, err
	}
	d, _ := delay.ToNumber()
	n, _ := retries.ToNumber()
	ro := rmOptions{recursive: rec.ToBoolean(), maxRetries: int(n), retryDelay: int(d)}
	if !rm {
		return ro, err
	}
	f := get("force")
	if err != nil {
		return rmOptions{}, err
	}
	if err := errors.ValidateBoolean(a.r, f, "options.force"); err != nil {
		return rmOptions{}, err
	}
	ro.force = f.ToBoolean()
	return ro, nil
}

// rmSync is node's: validateRmOptionsSync checks the options and, unless forced to remove a tree,
// lstats the path, validating it; the binding's rmSync removes it. The binding's rm does both, and
// fails in the frame of the one that failed.
func (a *api) rmSync(c js.FunctionCall) (js.Value, error) {
	a.at(sRmSyncOptions)
	o, err := a.rmdirOptions(c.Argument(1), true)
	if err != nil {
		return js.Value{}, err
	}
	if !o.force || !o.recursive {
		a.at(sRmSyncOptions)
	} else {
		a.at(sRmSyncPath)
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.runFailing("rm", func(fail error, throw func() error) error {
		switch {
		case isSyncCall(fail):
			return a.rmOptionsLstat(throw)
		case !rmChecked(fail):
			a.at(sRmSync)
		}
		return throw()
	}, p, o.recursive, o.force, o.maxRetries, o.retryDelay)
	return js.Value{}, err
}

// rmOptionsLstat runs fn in the frames of validateRmOptionsSync's lstatSync, which a failure's stack
// leaves out.
func (a *api) rmOptionsLstat(fn func() error) error {
	return a.in(sRmOptionsSyncHidden, js.Value{}, func() error {
		return a.in(sRmOptionsSyncLstat, js.Value{}, func() error { return a.in(sLstatSync, a.exports, fn) })
	})
}

// rmChecked is whether fail is a failure of validateRmOptionsSync's check of the path rm or rmdir
// removes, an lstat or stat of it or its being a directory, not of the removal.
func rmChecked(fail error) bool {
	var se *systemError
	return failedIn(fail, "lstat", "stat") || stderrors.As(fail, &se)
}

// rm is node's, which does not check the callback: one that is not a function throws when the
// removal is done.
func (a *api) rm(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sRmOptions)
	o, err := a.rmdirOptions(options, true)
	if err != nil {
		return js.Value{}, err
	}
	cb = cb.Keep()
	_, err = a.run("rm", func(res any, werr error) error {
		e := a.null()
		if werr != nil {
			var err error
			if e, err = a.errValue(werr); err != nil {
				return err
			}
		}
		f := cb
		if !cb.IsFunction() {
			var err error
			f, err = a.r.NewScopedFunction("", func(js.FunctionCall) (js.Value, error) {
				return js.Value{}, a.r.ThrowTypeError("callback is not a function")
			})
			if err != nil {
				return err
			}
		}
		return a.complete(removed(res, werr), f, e)
	}, p, o.recursive, o.force, o.maxRetries, o.retryDelay)
	return js.Value{}, err
}

// removed are the frames fs.rm's callback runs under: rimraf's from where it ended, else
// validateRmOptions's when its lstat failed or found a directory to remove without recursive.
func removed(res any, werr error) cbFrames {
	if end, ok := res.(rimrafEnd); ok {
		return end.frames()
	}
	var se *systemError
	if stderrors.As(werr, &se) {
		return cbFrames{sStatsOncomplete, []fsite{sRmOptionsIsDir, sRmChecked}}
	}
	return cbFrames{sStatsOncompleteErr, []fsite{sRmOptionsFailed, sRmChecked}}
}

// rmdirRemoved are the frames a recursive fs.rmdir's callback, makeCallback's, runs under:
// rimraf's from where it ended, validateRmOptions's when its lstat failed, else the rmdir's of
// what is no directory.
func rmdirRemoved(res any, werr error) cbFrames {
	if end, ok := res.(rimrafEnd); ok {
		f := end.frames()
		f.calls = append(f.calls, sMadeCallback)
		return f
	}
	if failedIn(werr, "lstat") {
		return cbFrames{sStatsOncompleteErr, []fsite{sRmOptionsFailed, sRmdirChecked, sMadeCallback}}
	}
	return madeCallback
}

// The binding's rmdir modes.
const (
	rmdirPlain = iota
	rmdirLstat
	rmdirStat
)

// rmdirSites are rmdir's or rmdirSync's calls: the warning for a recursive rmdir, the check of its
// options, and the check of the others.
type rmdirSites struct{ warn, rmOptions, options fsite }

var (
	rmdirAt     = rmdirSites{sRmdirWarn, sRmdirRmOptions, sRmdirOptions}
	rmdirSyncAt = rmdirSites{sRmdirSyncWarn, sRmdirSyncRmOptions, sRmdirSyncOptions}
	pRmdirAt    = rmdirSites{sPRmdirWarn, sPRmdirOptions, sPRmdirOptions}
)

// rmdirMode validates rmdir's options: rmdirPlain, or recursive (lstat- or stat-checked). A
// truthy options?.recursive warns DEP0147, before the validation (warnFirst, the callback and sync
// forms) or after it (fs.promises). o is a recursive removal's options.
func (a *api) rmdirMode(options js.Value, recursive int, warnFirst bool, at *rmdirSites) (mode int, o rmOptions, err error) {
	var rec js.Value
	if options.IsObject() {
		if rec, err = options.Get("recursive"); err != nil {
			return 0, o, err
		}
	}
	if warnFirst && rec.ToBoolean() {
		if at != nil {
			a.at(at.warn)
		}
		if err := a.rmdirRecursiveWarning(); err != nil {
			return 0, o, err
		}
	}
	if at != nil {
		if rec.ToBoolean() {
			a.at(at.rmOptions)
		} else {
			a.at(at.options)
		}
	}
	o, err = a.rmdirOptions(options, false)
	if err != nil || !o.recursive {
		return rmdirPlain, o, err
	}
	if !warnFirst {
		if at != nil {
			a.at(at.warn)
		}
		if err := a.rmdirRecursiveWarning(); err != nil {
			return 0, o, err
		}
	}
	return recursive, o, nil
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

// rmdirSync removes a tree in one binding call that checks it as validateRmOptionsSync does, and
// fails in the frame of the check or of the removal.
func (a *api) rmdirSync(c js.FunctionCall) (js.Value, error) {
	a.at(sRmdirSyncPath)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	mode, o, err := a.rmdirMode(c.Argument(1), rmdirLstat, true, &rmdirSyncAt)
	if err != nil {
		return js.Value{}, err
	}
	if mode == rmdirPlain {
		a.at(sRmdirSync)
		_, err = a.run("rmdir", nil, p, mode, 0, 0)
		return js.Value{}, err
	}
	_, err = a.runFailing("rmdir", func(fail error, throw func() error) error {
		switch {
		case isSyncCall(fail) && failedIn(fail, "lstat"):
			a.at(sRmdirSyncRmOptions)
			return a.rmOptionsLstat(throw)
		case rmChecked(fail):
			a.at(sRmdirSyncRmOptions)
		case failedIn(fail, "rmdir"): // what is not a directory, binding.rmdir's
			a.at(sRmdirSync)
		default:
			a.at(sRmdirSyncRm)
		}
		return throw()
	}, p, mode, o.maxRetries, o.retryDelay)
	return js.Value{}, err
}

func (a *api) rmdir(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	a.at(sRmdirCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	a.at(sRmdirPath)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	mode, o, err := a.rmdirMode(options, rmdirLstat, true, &rmdirAt)
	if err != nil {
		return js.Value{}, err
	}
	cb = cb.Keep()
	done := a.plain(cb)
	if mode != rmdirPlain {
		done = func(res any, werr error) error {
			e := a.null()
			if werr != nil {
				var err error
				if e, err = a.errValue(werr); err != nil {
					return err
				}
			}
			return a.complete(rmdirRemoved(res, werr), cb, e)
		}
	}
	_, err = a.run("rmdir", done, p, mode, o.maxRetries, o.retryDelay)
	return js.Value{}, err
}

// pathsSites are the calls of a function over paths: makeCallback (for one with a callback), the
// getValidatedPath of each path, and the binding's operation.
type pathsSites struct {
	callback, op fsite
	paths        []fsite
}

var (
	unlinkAt     = pathsSites{sUnlinkCallback, sUnlink, []fsite{sUnlinkPath}}
	unlinkSyncAt = pathsSites{0, sUnlinkSync, []fsite{sUnlinkSyncPath}}
	renameAt     = pathsSites{sRenameCallback, sRename, []fsite{sRenamePath, sRenameDest}}
	renameSyncAt = pathsSites{0, sRenameSync, []fsite{sRenameSyncPath, sRenameSyncDest}}
	linkAt       = pathsSites{sLinkCallback, sLink, []fsite{sLinkTarget, sLinkPath}}
	linkSyncAt   = pathsSites{0, sLinkSync, []fsite{sLinkSyncTarget, sLinkSyncPath}}
)

// pathsOp is a binding operation over validated paths (props names them), sync or with a callback
// first validated.
func (a *api) pathsOp(op string, c js.FunctionCall, cbFirst bool, at pathsSites, props ...string) (js.Value, error) {
	var done func(any, error) error
	cb := c.Argument(len(props))
	if cbFirst {
		a.at(at.callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
	}
	args := make([]any, len(props))
	for i, p := range props {
		a.at(at.paths[i])
		s, err := a.validatedPath(c.Argument(i), p)
		if err != nil {
			return js.Value{}, err
		}
		args[i] = s
	}
	if cbFirst {
		done = a.plain(cb.Keep())
	}
	a.at(at.op)
	_, err := a.run(op, done, args...)
	return js.Value{}, err
}

func (a *api) unlinkSync(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("unlink", c, false, unlinkSyncAt, "path")
}
func (a *api) unlink(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("unlink", c, true, unlinkAt, "path")
}
func (a *api) renameSync(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("rename", c, false, renameSyncAt, "oldPath", "newPath")
}
func (a *api) rename(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("rename", c, true, renameAt, "oldPath", "newPath")
}
func (a *api) linkSync(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("link", c, false, linkSyncAt, "existingPath", "newPath")
}
func (a *api) link(c js.FunctionCall) (js.Value, error) {
	return a.pathsOp("link", c, true, linkAt, "existingPath", "newPath")
}

func (a *api) copyFileSync(c js.FunctionCall) (js.Value, error) {
	a.at(sCopyFileSyncSrc)
	src, err := a.validatedPath(c.Argument(0), "src")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sCopyFileSyncDest)
	dest, err := a.validatedPath(c.Argument(1), "dest")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sCopyFileSync)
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
	a.at(sCopyFileSrc)
	src, err := a.validatedPath(c.Argument(0), "src")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sCopyFileDest)
	dest, err := a.validatedPath(c.Argument(1), "dest")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sCopyFileCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	a.at(sCopyFile)
	m, err := a.copyMode(mode)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("copyFile", a.plain(cb.Keep()), src, dest, m)
	return js.Value{}, err
}

// ── realpath / readlink / mkdtemp: a string result in an encoding ──────────────────────────────

// encodedSites are the calls of readlink, mkdtemp and realpath.native, sync or with a callback:
// makeCallback, getOptions, getValidatedPath, mkdtemp's warning and the binding's operation.
type encodedSites struct{ callback, options, path, warn, op fsite }

var (
	readlinkAt           = encodedSites{sReadlinkCallback, sReadlinkOptions, sReadlinkPath, 0, sReadlink}
	readlinkSyncAt       = encodedSites{0, sReadlinkSyncOptions, sReadlinkSyncPath, 0, sReadlinkSync}
	mkdtempAt            = encodedSites{sMkdtempCallback, sMkdtempOptions, sMkdtempPrefix, sMkdtempWarn, sMkdtemp}
	mkdtempSyncAt        = encodedSites{0, sMkdtempSyncOptions, sMkdtempSyncPrefix, sMkdtempSyncWarn, sMkdtempSync}
	realpathNativeAt     = encodedSites{sRealpathNativeCallback, sRealpathNativeCbOptions, sRealpathNativeCbPath, 0, sRealpathNativeCb}
	realpathSyncNativeAt = encodedSites{0, sRealpathNativeOptions, sRealpathNativePath, 0, sRealpathNative}
)

func (a *api) encodedSync(op, prop string, c js.FunctionCall, at encodedSites, extra ...any) (js.Value, error) {
	a.at(at.options)
	o, err := a.getOptions(c.Argument(1), nil)
	if err != nil {
		return js.Value{}, err
	}
	a.at(at.path)
	p, err := a.validatedPath(c.Argument(0), prop)
	if err != nil {
		return js.Value{}, err
	}
	if op == "mkdtemp" {
		a.at(at.warn)
		if err := a.templateWarning(p); err != nil {
			return js.Value{}, err
		}
	}
	a.at(at.op)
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

func (a *api) encodedAsync(op, prop string, path, options, cb js.Value, at encodedSites, extra ...any) error {
	a.at(at.options)
	o, err := a.getOptions(options, nil)
	if err != nil {
		return err
	}
	a.at(at.path)
	p, err := a.validatedPath(path, prop)
	if err != nil {
		return err
	}
	if op == "mkdtemp" {
		a.at(at.warn)
		if err := a.templateWarning(p); err != nil {
			return err
		}
	}
	a.at(at.op)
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

// realpathArg is the path of node's realpath and realpathSync in JS: a file URL's path, anything else
// made a string (p += ”), then checked for null bytes by validatePath.
func (a *api) realpathArg(v js.Value, url, str, validate fsite) (string, error) {
	a.at(url)
	p, err := a.toPathIfFileURL(v)
	if err != nil {
		return "", err
	}
	if !p.IsString() {
		a.at(str)
		s, err := a.r.ToPrimitive(p)
		if err != nil {
			return "", err
		}
		if !s.IsString() {
			ss, err := s.ToString()
			if err != nil {
				return "", err
			}
			s = a.val(ss)
		}
		p = s
	}
	a.at(validate)
	s := p.String()
	if strings.IndexByte(s, 0) >= 0 {
		return "", errors.ArgValue(a.r, "path", p, "must be a string, Uint8Array, or URL without null bytes")
	}
	return s, nil
}

// realpathSync resolves the path in one binding call, which fails in the frame of node's lstat, stat
// or readlink that failed.
func (a *api) realpathSync(c js.FunctionCall) (js.Value, error) {
	a.at(sRealpathSyncOptions)
	o, err := a.getOptions(c.Argument(1), nil)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.realpathArg(c.Argument(0), sRealpathSyncURL, sRealpathSyncString, sRealpathSyncPath)
	if err != nil {
		return js.Value{}, err
	}
	key, err := a.cacheKey()
	if err != nil {
		return js.Value{}, err
	}
	cache, err := o.GetKey(key)
	if err != nil {
		return js.Value{}, err
	}
	if abs, aerr := a.b.st.Abs(p); aerr == nil && !cache.IsNullish() {
		hit, err := (&realpathCache{r: a.r, v: cache}).get(abs)
		if err != nil || hit.ToBoolean() {
			return hit, err
		}
	}
	res, err := a.runFailing("realpath", func(fail error, throw func() error) error {
		var root rootMissing
		var cf cacheFailure
		switch {
		case stderrors.As(fail, &cf):
			return cf.err
		case stderrors.As(fail, &root) && root.first:
			a.at(sRealpathSyncRoot)
		case stderrors.As(fail, &root):
			a.at(sRealpathSyncLinkRoot)
		case failedIn(fail, "stat"):
			a.at(sRealpathSyncStat)
		case failedIn(fail, "readlink"):
			a.at(sRealpathSyncLink)
		default:
			a.at(sRealpathSyncLstat)
		}
		return throw()
	}, p, false, cache)
	if err != nil {
		return js.Value{}, err
	}
	enc, err := o.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	return a.encodeResult(res.(realpathEnd).path, enc)
}

func (a *api) realpathSyncNative(c js.FunctionCall) (js.Value, error) {
	return a.encodedSync("realpath", "path", c, realpathSyncNativeAt, true)
}

func (a *api) realpath(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb = options
	} else {
		a.at(sRealpathCallback)
		if err := a.validateFunction(cb); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sRealpathOptions)
	o, err := a.getOptions(options, nil)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.realpathArg(c.Argument(0), sRealpathURL, sRealpathString, sRealpathPath)
	if err != nil {
		return js.Value{}, err
	}
	o, cb = o.Keep(), cb.Keep()
	_, err = a.run("realpath", func(res any, werr error) error {
		if werr != nil {
			e, err := a.errValue(werr)
			if err != nil {
				return err
			}
			return a.complete(realpathFailed(werr), cb, e)
		}
		end := res.(realpathEnd)
		done := func() error {
			enc, err := o.Get("encoding")
			if err != nil {
				return err
			}
			v, err := a.encodeResult(end.path, enc)
			if err != nil {
				return err
			}
			frames := cbFrames{calls: []fsite{sRealpathLoop}}
			if end.fifo {
				frames.calls[0] = sRealpathLoopFifo
			}
			switch end.root {
			case rootFirst:
				frames = cbFrames{sStatsOncomplete, []fsite{sRealpathRootChecked, frames.calls[0]}}
			case rootLink:
				frames = cbFrames{sStatsOncomplete, []fsite{sRealpathLinkRootChecked, frames.calls[0]}}
			}
			return a.complete(frames, cb, a.null(), v)
		}
		if end.root != 0 {
			return done()
		}
		loop, err := a.r.NewScopedFunction("LOOP", func(js.FunctionCall) (js.Value, error) { return js.Value{}, done() })
		if err != nil {
			return err
		}
		return a.nextTick(loop)
	}, p, false)
	return js.Value{}, err
}

// realpathFailed are the frames realpath's callback gets a failure under: gotStat's for an lstat's,
// fs.stat's callback's for a link's stat, gotTarget's for its readlink, and fs.lstat's callback's for
// a Windows root's.
func realpathFailed(werr error) cbFrames {
	var root rootMissing
	switch {
	case stderrors.As(werr, &root) && root.first:
		return cbFrames{sStatsOncompleteErr, []fsite{sRealpathRootFailed}}
	case stderrors.As(werr, &root):
		return cbFrames{sStatsOncompleteErr, []fsite{sRealpathLinkRootFailed}}
	case failedIn(werr, "stat"):
		return cbFrames{sStatsOncompleteErr, []fsite{sRealpathStatFailed}}
	case failedIn(werr, "readlink"):
		return cbFrames{sOncomplete, []fsite{sRealpathReadlinked, sRealpathGotTarget}}
	}
	return cbFrames{sStatsOncompleteErr, []fsite{sRealpathGotStat}}
}

func (a *api) realpathNative(c js.FunctionCall) (js.Value, error) {
	cb := or(c.Argument(2), c.Argument(1))
	a.at(sRealpathNativeCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.encodedAsync("realpath", "path", c.Argument(0), c.Argument(1), cb, realpathNativeAt, true)
}

func (a *api) readlinkSync(c js.FunctionCall) (js.Value, error) {
	return a.encodedSync("readlink", "path", c, readlinkSyncAt)
}

func (a *api) readlink(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	if c.Argument(1).IsFunction() {
		cb = c.Argument(1)
	}
	a.at(sReadlinkCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.encodedAsync("readlink", "path", c.Argument(0), c.Argument(1), cb, readlinkAt)
}

func (a *api) mkdtempSync(c js.FunctionCall) (js.Value, error) {
	return a.encodedSync("mkdtemp", "prefix", c, mkdtempSyncAt)
}

func (a *api) mkdtemp(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	if c.Argument(1).IsFunction() {
		cb = c.Argument(1)
	}
	a.at(sMkdtempCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.encodedAsync("mkdtemp", "prefix", c.Argument(0), c.Argument(1), cb, mkdtempAt)
}

// ── open / close ────────────────────────────────────────────────────────────────────────────────

func (a *api) openSync(c js.FunctionCall) (js.Value, error) {
	p, flags, mode, err := a.openArgs(c.Argument(0), c.Argument(1), c.Argument(2), false)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sOpenSync)
	res, err := a.run("open", nil, p, flags, mode)
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) open(c js.FunctionCall) (js.Value, error) {
	a.at(sOpenPath)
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
		a.at(sOpenMode)
		if mode, err = a.parseFileMode(c.Argument(2), "mode", 0o666, true); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sOpenFlags)
	f, err := a.stringToFlags(flags, "flags")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sOpenCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	_, err = a.run("open", a.plain(cb.Keep()), p, f, mode)
	return js.Value{}, err
}

func (a *api) closeSync(c js.FunctionCall) (js.Value, error) {
	a.at(sCloseSync)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("close", nil, fd)
	return js.Value{}, err
}

// close checks its callback, unless it is to be the default, before the binding checks the fd.
func (a *api) close(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(1)
	if !cb.IsUndefined() {
		a.at(sCloseCallback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sClose)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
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

// orZero is `v |= 0`: v's ToInt32, which a BigInt does not mix with.
func (a *api) orZero(v js.Value) (int32, error) {
	n, err := a.r.ToNumeric(v)
	if err != nil {
		return 0, err
	}
	if n.IsBigInt() {
		return 0, a.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
	}
	f, _ := n.ToNumber()
	return toInt32(f), nil
}

func (a *api) readSync(c js.FunctionCall) (js.Value, error) {
	a.at(sReadSyncFd)
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buf := c.Argument(1)
	a.at(sReadSyncBuffer)
	if err := a.validateBuffer(buf, "buffer"); err != nil {
		return js.Value{}, err
	}
	offset, length, position := c.Argument(2), c.Argument(3), c.Argument(4)
	if len(c.Arguments) <= 3 || (c.Argument(2).IsObject() || c.Argument(2).IsNull()) {
		if !c.Argument(2).IsUndefined() {
			a.at(sReadSyncOptions)
			if err := errors.ValidateObject(a.r, c.Argument(2), "options", errors.AllowNullable); err != nil {
				return js.Value{}, err
			}
		}
		if _, offset, length, position, err = a.readParams(c.Argument(2), buf, false); err != nil {
			return js.Value{}, err
		}
	}
	if offset.IsUndefined() {
		offset = a.val(0)
	} else {
		a.at(sReadSyncOffset)
		if err := errors.ValidateIntegerIn(a.r, offset, "offset", 0, 1<<53-1); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sReadSyncLengthInt)
	n, err := a.orZero(length)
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
		a.at(sReadSyncEmpty)
		return js.Value{}, errors.ArgValue(a.r, "buffer", buf, "is empty and cannot be written")
	}
	off, _ := offset.ToNumber()
	a.at(sReadSyncLength)
	if err := a.offsetLengthRead(off, float64(n), bl); err != nil {
		return js.Value{}, err
	}
	if position.IsNullish() {
		position = a.val(-1)
	} else {
		a.at(sReadSyncPosition)
		if err := a.validatePosition(position, "position"); err != nil {
			return js.Value{}, err
		}
	}
	view, err := a.asBytes(buf)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sReadSync)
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
				a.at(sReadOptions)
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
			a.at(sReadParams)
			if err := errors.ValidateObject(a.r, params, "options", 0); err != nil {
				return js.Value{}, err
			}
		}
		if _, offset, length, position, err = a.readParams(params, buf, false); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sReadBuffer)
	if err := a.validateBuffer(buf, "buffer"); err != nil {
		return js.Value{}, err
	}
	a.at(sReadCallback)
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	if offset.IsNullish() {
		offset = a.val(0)
	} else {
		a.at(sReadOffset)
		if err := errors.ValidateIntegerIn(a.r, offset, "offset", 0, 1<<53-1); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sReadLengthInt)
	n, err := a.orZero(length)
	if err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		tick, err := a.r.NewScopedFunction("tick", func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.complete(cbFrames{calls: []fsite{sReadTickCall}}, cb, a.null(), a.val(0), buf)
		})
		if err != nil {
			return js.Value{}, err
		}
		cb, buf = cb.Keep(), buf.Keep()
		a.at(sReadTick)
		return js.Value{}, a.nextTick(tick)
	}
	bl, err := a.byteLengthOpt(buf)
	if err != nil {
		return js.Value{}, err
	}
	if bl == 0 {
		a.at(sReadEmpty)
		return js.Value{}, errors.ArgValue(a.r, "buffer", buf, "is empty and cannot be written")
	}
	off, _ := offset.ToNumber()
	a.at(sReadLength)
	if err := a.offsetLengthRead(off, float64(n), bl); err != nil {
		return js.Value{}, err
	}
	if position.IsNullish() {
		position = a.val(-1)
	} else {
		a.at(sReadPosition)
		if err := a.validatePosition(position, "position"); err != nil {
			return js.Value{}, err
		}
	}
	view, err := a.asBytes(buf)
	if err != nil {
		return js.Value{}, err
	}
	cb, buf = cb.Keep(), buf.Keep()
	a.at(sRead)
	_, err = a.run("read", a.counted(sReadWrapper, cb, buf), fd, view, off, n, positionNumber(position))
	return js.Value{}, err
}

// counted calls cb(err, n || 0, buf) under the frame of node's oncomplete wrapper.
func (a *api) counted(wrapper fsite, cb, buf js.Value) func(any, error) error {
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
		return a.complete(cbFrames{oncomplete: wrapper}, cb, e, n, buf)
	}
}

// writeSites are write's or writeSync's checks: of the offset, of the offset and length, of a string
// and of its encoding.
type writeSites struct{ offset, length, data, encoding fsite }

var (
	writeAt     = writeSites{sWriteOffset, sWriteLength, sWriteData, sWriteEncoding}
	writeSyncAt = writeSites{sWriteSyncOffset, sWriteSyncLength, sWriteSyncData, sWriteSyncEncoding}
)

// writeArgs is node's writeArgs: [bytes, offset, length, position] for the binding.
func (a *api) writeArgs(buf, offsetOrOptions, length, position js.Value, at writeSites) (js.Value, float64, float64, float64, error) {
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
		} else {
			a.at(at.offset)
			if err := errors.ValidateIntegerIn(a.r, offset, "offset", 0, 1<<53-1); err != nil {
				return js.Value{}, 0, 0, 0, err
			}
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
		a.at(at.length)
		if err := a.offsetLengthWrite(off, n, length, bl); err != nil {
			return js.Value{}, 0, 0, 0, err
		}
		view, err := a.asBytes(buf)
		return view, off, n, pos, err
	}
	a.at(at.data)
	if err := a.validateStringAfterView(buf, "buffer"); err != nil {
		return js.Value{}, 0, 0, 0, err
	}
	a.at(at.encoding)
	if err := a.validateEncoding(buf, length); err != nil {
		return js.Value{}, 0, 0, 0, err
	}
	b, n, err := a.stringBytes(buf, length)
	return b, 0, n, positionOrCurrent(offset), err
}

func (a *api) writeSync(c js.FunctionCall) (js.Value, error) {
	a.at(sWriteSyncFd)
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	b, off, n, pos, err := a.writeArgs(c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), writeSyncAt)
	if err != nil {
		return js.Value{}, err
	}
	// the binding's call, which handleErrorFromBinding throws a failure of after
	if c.Argument(1).IsArrayBufferView() {
		a.at(sWriteSyncBuffer)
	} else {
		a.at(sWriteSyncString)
	}
	res, err := a.runFailing("write", func(fail error, throw func() error) error {
		if !isSyncCall(fail) {
			a.at(sWriteSync)
		}
		return throw()
	}, fd, b, off, n, pos)
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) write(c js.FunctionCall) (js.Value, error) {
	a.at(sWriteFd)
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buf, offset, length, position, cb := c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5)
	var b js.Value
	var off, n, pos float64
	if buf.IsArrayBufferView() {
		a.at(sWriteCallback)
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
		b, off, n, pos, err = a.writeArgs(buf, offset, length, position, writeAt)
	} else {
		a.at(sWriteData)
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
		a.at(sWriteStringCallback)
		if cb, err = a.maybeCallback(position); err != nil {
			return js.Value{}, err
		}
		b, off, n, pos, err = a.writeArgs(buf, offset, length, js.Value{}, writeAt)
	}
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("write", a.counted(sWriteWrapper, cb.Keep(), buf.Keep()), fd, b, off, n, pos)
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
	a.at(sWritevSyncFd)
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sWritevSyncBuffers)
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
	a.at(sWritevSync)
	res, err := a.run("write", nil, fd, b, 0, n, positionOrCurrent(c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) writev(c js.FunctionCall) (js.Value, error) {
	a.at(sWritevFd)
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buffers := c.Argument(1)
	a.at(sWritevBuffers)
	if err := a.validateBufferArray(buffers); err != nil {
		return js.Value{}, err
	}
	a.at(sWritevCallback)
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
	_, err = a.run("write", a.counted(sWritevWrapper, cb.Keep(), buffers.Keep()), fd, b, 0, n, positionOrCurrent(c.Argument(2)))
	return js.Value{}, err
}

func (a *api) readvSync(c js.FunctionCall) (js.Value, error) {
	a.at(sReadvSyncFd)
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sReadvSyncBuffers)
	if err := a.validateBufferArray(c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	a.at(sReadvSync)
	res, err := a.run("readv", nil, fd, c.Argument(1), positionOrCurrent(c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	return a.b.toJS(res)
}

func (a *api) readv(c js.FunctionCall) (js.Value, error) {
	a.at(sReadvFd)
	fd, err := a.fd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	buffers := c.Argument(1)
	a.at(sReadvBuffers)
	if err := a.validateBufferArray(buffers); err != nil {
		return js.Value{}, err
	}
	a.at(sReadvCallback)
	cb, err := a.maybeCallback(or(c.Argument(3), c.Argument(2)))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("readv", a.counted(sReadvWrapper, cb.Keep(), buffers.Keep()), fd, buffers, positionOrCurrent(c.Argument(2)))
	return js.Value{}, err
}

// ── fsync / truncate / chmod / chown / utimes / symlink ─────────────────────────────────────────

// fdOp is fsync or fdatasync, sync or with a callback, checked at callback (makeCallback): the
// binding checks the fd at op.
func (a *api) fdOp(name string, c js.FunctionCall, withCb bool, callback, op fsite) (js.Value, error) {
	var done func(any, error) error
	if withCb {
		cb := c.Argument(1)
		a.at(callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	a.at(op)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run(name, done, fd)
	return js.Value{}, err
}

func (a *api) fsyncSync(c js.FunctionCall) (js.Value, error) {
	return a.fdOp("fsync", c, false, 0, sFsyncSync)
}

func (a *api) fsync(c js.FunctionCall) (js.Value, error) {
	return a.fdOp("fsync", c, true, sFsyncCallback, sFsync)
}

func (a *api) fdatasyncSync(c js.FunctionCall) (js.Value, error) {
	return a.fdOp("fdatasync", c, false, 0, sFdatasyncSync)
}

func (a *api) fdatasync(c js.FunctionCall) (js.Value, error) {
	return a.fdOp("fdatasync", c, true, sFdatasyncCallback, sFdatasync)
}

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
	a.at(sFtruncateSyncLen)
	n, err := a.truncLen(l)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sFtruncateSync)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("ftruncate", nil, fd, n)
	return js.Value{}, err
}

// ftruncate checks the length and the callback before the binding checks the fd.
func (a *api) ftruncate(c js.FunctionCall) (js.Value, error) {
	l, cb := c.Argument(1), c.Argument(2)
	if l.IsUndefined() {
		l = a.val(0)
	}
	if l.IsFunction() {
		cb, l = l, a.val(0)
	}
	a.at(sFtruncateLen)
	n, err := a.truncLen(l)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sFtruncateCallback)
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	a.at(sFtruncate)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("ftruncate", a.plain(cb.Keep()), fd, n)
	return js.Value{}, err
}

// truncateWarning is showTruncateDeprecation: DEP0081 once, for a truncate given an fd.
func (a *api) truncateWarning() error {
	if a.truncateWarned {
		return nil
	}
	a.truncateWarned = true
	return a.emitWarning("Using fs.truncate with a file descriptor is deprecated. Please use "+
		"fs.ftruncate with a file descriptor instead.", "DeprecationWarning", "DEP0081")
}

// truncateSync is node's: an fd is ftruncateSync's, with a warning; a path is opened by openSync,
// truncated by ftruncateSync, which checks the length, and closed by closeSync.
func (a *api) truncateSync(c js.FunctionCall) (js.Value, error) {
	if c.Argument(0).IsNumber() {
		a.at(sTruncateSyncWarn)
		if err := a.truncateWarning(); err != nil {
			return js.Value{}, err
		}
		a.at(sTruncateSyncFd)
		return inV(a, sFtruncateSyncLen, a.exports, func() (js.Value, error) { return a.ftruncateSync(c) })
	}
	l := c.Argument(1)
	if l.IsUndefined() {
		l = a.val(0)
	}
	nested := func(s fsite, fn js.Func, args ...js.Value) (js.Value, error) {
		return inV(a, s, a.exports, func() (js.Value, error) {
			return fn(js.FunctionCall{This: a.exports, Arguments: args})
		})
	}
	a.at(sTruncateSyncOpen)
	fd, err := nested(sOpenSyncPath, a.openSync, c.Argument(0), a.val("r+"))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sTruncateSyncTruncate)
	_, terr := nested(sFtruncateSyncLen, a.ftruncateSync, fd, l)
	a.at(sTruncateSyncClose)
	if _, err := nested(sCloseSync, a.closeSync, fd); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, terr
}

// truncate is node's: an fd is ftruncate's, with a warning; a path is opened by fs.open once the
// length and the callback are checked.
func (a *api) truncate(c js.FunctionCall) (js.Value, error) {
	if c.Argument(0).IsNumber() {
		a.at(sTruncateWarn)
		if err := a.truncateWarning(); err != nil {
			return js.Value{}, err
		}
		a.at(sTruncateFd)
		return inV(a, sFtruncateLen, a.exports, func() (js.Value, error) { return a.ftruncate(c) })
	}
	l, cb := c.Argument(1), c.Argument(2)
	if l.IsFunction() {
		cb, l = l, a.val(0)
	} else if l.IsUndefined() {
		l = a.val(0)
	}
	a.at(sTruncateLen)
	n, err := a.truncLen(l)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sTruncateCallback)
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	a.at(sTruncateOpen)
	p, err := inV(a, sOpenPath, a.exports, func() (string, error) { return a.path(c.Argument(0)) })
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("truncate", a.plainUnder(truncated, cb.Keep()), p, n)
	return js.Value{}, err
}

// truncated are the frames truncate's callback runs under: those of the callback of fs.open, or of
// that of fs.close once the file is truncated.
func truncated(werr error) cbFrames {
	if failedIn(werr, "open") {
		return cbFrames{sOncomplete, []fsite{sTruncateOpened}}
	}
	return cbFrames{sOncomplete, []fsite{sTruncateClosed}}
}

// modeSites are the calls of chmod, fchmod and their sync forms: getValidatedPath (chmod's),
// parseFileMode, makeCallback and the binding's operation (which checks fchmod's fd).
type modeSites struct{ path, mode, callback, op fsite }

var (
	chmodAt      = modeSites{sChmodPath, sChmodMode, sChmodCallback, sChmod}
	chmodSyncAt  = modeSites{sChmodSyncPath, sChmodSyncMode, 0, sChmodSync}
	fchmodAt     = modeSites{0, sFchmodMode, sFchmodCallback, sFchmod}
	fchmodSyncAt = modeSites{0, sFchmodSyncMode, 0, sFchmodSync}
)

func (a *api) chmodOf(c js.FunctionCall, withCb bool, at modeSites) (js.Value, error) {
	a.at(at.path)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	a.at(at.mode)
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	var done func(any, error) error
	if withCb {
		cb := c.Argument(2)
		a.at(at.callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	a.at(at.op)
	_, err = a.run("chmod", done, p, m)
	return js.Value{}, err
}

func (a *api) chmodSync(c js.FunctionCall) (js.Value, error) { return a.chmodOf(c, false, chmodSyncAt) }
func (a *api) chmod(c js.FunctionCall) (js.Value, error)     { return a.chmodOf(c, true, chmodAt) }

// fchmodOf parses the mode and checks the callback before the binding checks the fd.
func (a *api) fchmodOf(c js.FunctionCall, withCb bool, at modeSites) (js.Value, error) {
	a.at(at.mode)
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	var done func(any, error) error
	if withCb {
		cb := c.Argument(2)
		a.at(at.callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	a.at(at.op)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("fchmod", done, fd, m)
	return js.Value{}, err
}

func (a *api) fchmodSync(c js.FunctionCall) (js.Value, error) {
	return a.fchmodOf(c, false, fchmodSyncAt)
}

func (a *api) fchmod(c js.FunctionCall) (js.Value, error) { return a.fchmodOf(c, true, fchmodAt) }

// ownerSites are the calls of chown, lchown, fchown and their sync forms: makeCallback,
// getValidatedPath (not fchown's), the checks of the uid and the gid, and the binding's operation
// (which checks fchown's fd).
type ownerSites struct{ callback, path, uid, gid, op fsite }

var (
	chownAt      = ownerSites{sChownCallback, sChownPath, sChownUID, sChownGID, sChown}
	chownSyncAt  = ownerSites{0, sChownSyncPath, sChownSyncUID, sChownSyncGID, sChownSync}
	lchownAt     = ownerSites{sLchownCallback, sLchownPath, sLchownUID, sLchownGID, sLchown}
	lchownSyncAt = ownerSites{0, sLchownSyncPath, sLchownSyncUID, sLchownSyncGID, sLchownSync}
	fchownAt     = ownerSites{sFchownCallback, 0, sFchownUID, sFchownGID, sFchown}
	fchownSyncAt = ownerSites{0, 0, sFchownSyncUID, sFchownSyncGID, sFchownSync}
)

func (a *api) owners(c js.FunctionCall, at ownerSites) error {
	a.at(at.uid)
	if err := errors.ValidateIntegerIn(a.r, c.Argument(1), "uid", -1, kMaxUserId); err != nil {
		return err
	}
	a.at(at.gid)
	return errors.ValidateIntegerIn(a.r, c.Argument(2), "gid", -1, kMaxUserId)
}

func (a *api) chownOf(op string, c js.FunctionCall, withCb bool, at ownerSites) (js.Value, error) {
	var done func(any, error) error
	if withCb {
		cb := c.Argument(3)
		a.at(at.callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	a.at(at.path)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	if err := a.owners(c, at); err != nil {
		return js.Value{}, err
	}
	a.at(at.op)
	_, err = a.run(op, done, p, c.Argument(1), c.Argument(2))
	return js.Value{}, err
}

func (a *api) chownSync(c js.FunctionCall) (js.Value, error) {
	return a.chownOf("chown", c, false, chownSyncAt)
}

func (a *api) chown(c js.FunctionCall) (js.Value, error) {
	return a.chownOf("chown", c, true, chownAt)
}

func (a *api) lchownSync(c js.FunctionCall) (js.Value, error) {
	return a.chownOf("lchown", c, false, lchownSyncAt)
}

func (a *api) lchown(c js.FunctionCall) (js.Value, error) {
	return a.chownOf("lchown", c, true, lchownAt)
}

// fchownOf checks the ids and the callback before the binding checks the fd.
func (a *api) fchownOf(c js.FunctionCall, withCb bool, at ownerSites) (js.Value, error) {
	if err := a.owners(c, at); err != nil {
		return js.Value{}, err
	}
	var done func(any, error) error
	if withCb {
		cb := c.Argument(3)
		a.at(at.callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	a.at(at.op)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("fchown", done, fd, c.Argument(1), c.Argument(2))
	return js.Value{}, err
}

func (a *api) fchownSync(c js.FunctionCall) (js.Value, error) {
	return a.fchownOf(c, false, fchownSyncAt)
}

func (a *api) fchown(c js.FunctionCall) (js.Value, error) { return a.fchownOf(c, true, fchownAt) }

// oSymlink is O_SYMLINK where the system has it (macOS): lchmod exists only there.
func oSymlink() (int, bool) {
	for _, f := range openFlags {
		if f.name == "O_SYMLINK" {
			return f.value, true
		}
	}
	return 0, false
}

// lchmodSync is node's: the link opened by openSync with O_SYMLINK, its mode set by fchmodSync,
// which parses it, and closed by closeSync.
func (a *api) lchmodSync(c js.FunctionCall) (js.Value, error) {
	sym, _ := oSymlink()
	wronly := 0
	for _, f := range openFlags {
		if f.name == "O_WRONLY" {
			wronly = f.value
		}
	}
	nested := func(s fsite, fn js.Func, args ...js.Value) (js.Value, error) {
		return inV(a, s, a.exports, func() (js.Value, error) {
			return fn(js.FunctionCall{This: a.exports, Arguments: args})
		})
	}
	a.at(sLchmodSyncOpen)
	fd, err := nested(sOpenSyncPath, a.openSync, c.Argument(0), a.val(wronly|sym))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sLchmodSyncChmod)
	_, cerr := nested(sFchmodSyncMode, a.fchmodSync, fd, c.Argument(1))
	a.at(sLchmodSyncClose)
	if _, err := nested(sCloseSync, a.closeSync, fd); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, cerr
}

func (a *api) lchmod(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	a.at(sLchmodCallback)
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	a.at(sLchmodMode)
	m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sLchmodOpen)
	p, err := inV(a, sOpenPath, a.exports, func() (string, error) { return a.path(c.Argument(0)) })
	if err != nil {
		return js.Value{}, err
	}
	sym, _ := oSymlink()
	_, err = a.run("lchmod", a.plain(cb.Keep()), p, sym, m)
	return js.Value{}, err
}

// timesSites are the calls of utimes, lutimes, futimes and their sync forms: makeCallback,
// getValidatedPath (not futimes'), toUnixTimestamp of each time and the binding's operation (which
// checks futimes' fd).
type timesSites struct{ callback, path, atime, mtime, op fsite }

var (
	utimesAt      = timesSites{sUtimesCallback, sUtimesPath, sUtimesAtime, sUtimesMtime, sUtimes}
	utimesSyncAt  = timesSites{0, sUtimesSyncPath, sUtimesSyncAtime, sUtimesSyncMtime, sUtimesSync}
	lutimesAt     = timesSites{sLutimesCallback, sLutimesPath, sLutimesAtime, sLutimesMtime, sLutimes}
	lutimesSyncAt = timesSites{0, sLutimesSyncPath, sLutimesSyncAtime, sLutimesSyncMtime, sLutimesSync}
	futimesAt     = timesSites{sFutimesCallback, 0, sFutimesAtime, sFutimesMtime, sFutimes}
	futimesSyncAt = timesSites{0, 0, sFutimesSyncAtime, sFutimesSyncMtime, sFutimesSync}
)

func (a *api) utimesSync(c js.FunctionCall) (js.Value, error) {
	return a.utimesOf("utimes", c, false, utimesSyncAt)
}

func (a *api) utimes(c js.FunctionCall) (js.Value, error) {
	return a.utimesOf("utimes", c, true, utimesAt)
}

func (a *api) lutimesSync(c js.FunctionCall) (js.Value, error) {
	return a.utimesOf("lutimes", c, false, lutimesSyncAt)
}

func (a *api) lutimes(c js.FunctionCall) (js.Value, error) {
	return a.utimesOf("lutimes", c, true, lutimesAt)
}

// times are the two times, each toUnixTimestamp(time, name).
func (a *api) times(c js.FunctionCall, at timesSites, names ...string) (float64, float64, error) {
	a.at(at.atime)
	atime, err := a.toUnixTimestamp(c.Argument(1), names[0])
	if err != nil {
		return 0, 0, err
	}
	a.at(at.mtime)
	mtime, err := a.toUnixTimestamp(c.Argument(2), names[1])
	return atime, mtime, err
}

// utimesOf is utimes or lutimes: the callback, the path, then the two times.
func (a *api) utimesOf(op string, c js.FunctionCall, withCb bool, at timesSites) (js.Value, error) {
	var done func(any, error) error
	if withCb {
		cb := c.Argument(3)
		a.at(at.callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	a.at(at.path)
	p, err := a.path(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	atime, mtime, err := a.times(c, at, "time", "time")
	if err != nil {
		return js.Value{}, err
	}
	a.at(at.op)
	_, err = a.run(op, done, p, atime, mtime)
	return js.Value{}, err
}

// futimesOf is futimes or futimesSync: the times and the callback, then the binding checks the fd.
func (a *api) futimesOf(c js.FunctionCall, withCb bool, at timesSites) (js.Value, error) {
	atime, mtime, err := a.times(c, at, "atime", "mtime")
	if err != nil {
		return js.Value{}, err
	}
	var done func(any, error) error
	if withCb {
		cb := c.Argument(3)
		a.at(at.callback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
		done = a.plain(cb.Keep())
	}
	a.at(at.op)
	fd, err := a.bindingFd(c.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.run("futimes", done, fd, atime, mtime)
	return js.Value{}, err
}

func (a *api) futimesSync(c js.FunctionCall) (js.Value, error) {
	return a.futimesOf(c, false, futimesSyncAt)
}

func (a *api) futimes(c js.FunctionCall) (js.Value, error) { return a.futimesOf(c, true, futimesAt) }

// symlinkType is validateOneOf(type, 'type', ['dir', 'file', 'junction', null, undefined]).
func (a *api) symlinkType(typ js.Value) error {
	return errors.ValidateOneOf(a.r, typ, "type", a.val("dir"), a.val("file"), a.val("junction"), a.null(), js.Value{})
}

func (a *api) symlinkSync(c js.FunctionCall) (js.Value, error) {
	typ := c.Argument(2)
	a.at(sSymlinkSyncType)
	if err := a.symlinkType(typ); err != nil {
		return js.Value{}, err
	}
	a.at(sSymlinkSyncTarget)
	target, err := a.validatedPath(c.Argument(0), "target")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sSymlinkSyncPath)
	p, err := a.path(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sSymlinkSync)
	_, err = a.run("symlink", nil, target, p, typ)
	return js.Value{}, err
}

// symlink is node's: with no callback the type is the callback, checked by makeCallback; else the
// type is checked.
func (a *api) symlink(c js.FunctionCall) (js.Value, error) {
	typ, cb := c.Argument(2), c.Argument(3)
	if cb.IsUndefined() {
		cb, typ = typ, js.Value{}
		a.at(sSymlinkCallback)
		if err := a.makeCallback(cb); err != nil {
			return js.Value{}, err
		}
	} else {
		a.at(sSymlinkType)
		if err := a.symlinkType(typ); err != nil {
			return js.Value{}, err
		}
		if err := a.validateFunction(cb); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sSymlinkTarget)
	target, err := a.validatedPath(c.Argument(0), "target")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sSymlinkPath)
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
