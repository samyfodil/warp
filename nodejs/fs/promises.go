package fs

import (
	stderrors "errors"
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
		{"cp", 3, a.pCp},
		{"glob", 2, nil}, // an async generator function, installPromisesGlob's
		{"open", 3, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) {
				return a.openHandle(c.Argument(0), c.Argument(1), c.Argument(2), c.This)
			})
		}},
		{"opendir", 3, a.pOpendir},
		{"rename", 2, a.pPaths("rename", sPRename, pathAt{"oldPath", sPRenameOld}, pathAt{"newPath", sPRenameNew})},
		{"truncate", 1, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) {
				return a.pathOp(c.Argument(0), a.val("r+"), js.Value{}, poTruncate, false, c.This, c.Argument(1))
			})
		}},
		{"rm", 2, a.pRm},
		{"rmdir", 2, a.pRmdir},
		{"mkdir", 2, a.pMkdir},
		{"readdir", 2, a.pReaddir},
		{"readlink", 2, a.pEncoded("readlink", "oldPath", pEncodedSites{sPReadlinkOptions, sPReadlinkPath, 0, sPReadlink})},
		{"symlink", 3, a.pSymlink},
		{"lstat", 1, a.pStat("lstat", pLstatAt)},
		{"stat", 1, a.pStat("stat", pStatAt)},
		{"statfs", 1, a.pStatfs},
		{"link", 2, a.pPaths("link", sPLink, pathAt{"existingPath", sPLinkExisting}, pathAt{"newPath", sPLinkNew})},
		{"unlink", 1, a.pPaths("unlink", sPUnlink, pathAt{"path", sPUnlinkPath})},
		{"chmod", 2, a.pChmod},
		{"lchmod", 2, a.pLchmod},
		{"lchown", 3, a.pChown("lchown", pLchownAt)},
		{"chown", 3, a.pChown("chown", pChownAt)},
		{"utimes", 3, a.pUtimes("utimes", pUtimesAt)},
		{"lutimes", 3, a.pUtimes("lutimes", pLutimesAt)},
		{"realpath", 2, a.pEncoded("realpath", "path", pEncodedSites{sPRealpathOptions, sPRealpathPath, 0, sPRealpath}, true)},
		{"mkdtemp", 2, a.pEncoded("mkdtemp", "prefix", pEncodedSites{sPMkdtempOptions, sPMkdtempPath, sPMkdtempWarn, sPMkdtemp})},
		{"writeFile", 3, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) {
				return a.promisesWriteFile(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
			})
		}},
		{"appendFile", 3, a.pAppendFile},
		{"readFile", 2, func(c js.FunctionCall) (js.Value, error) {
			return a.asyncFn(func() (js.Value, error) { return a.promisesReadFile(c.This, c.Argument(0), c.Argument(1)) })
		}},
		{"watch", 1, nil}, // an async generator function, installPromisesWatch's
	}
}

func (a *api) pAccess(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		a.at(sPAccessPath)
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPAccessMode)
		m, err := a.validMode(c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("access", awaitAt(sPAccess, c.This), a.none, p, m)
	})
}

func (a *api) pCopyFile(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		a.at(sPCopyFileSrc)
		src, err := a.validatedPath(c.Argument(0), "src")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPCopyFileDest)
		dest, err := a.validatedPath(c.Argument(1), "dest")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPCopyFileMode)
		m, err := a.copyMode(c.Argument(2))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("copyFile", awaitAt(sPCopyFile, c.This), a.none, src, dest, m)
	})
}

// pathAt is a path argument named prop, checked at site.
type pathAt struct {
	prop string
	site fsite
}

// pPaths is a function of paths, the binding's op of them, awaited at await.
func (a *api) pPaths(op string, await fsite, paths ...pathAt) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			args := make([]any, len(paths))
			for i, pa := range paths {
				a.at(pa.site)
				p, err := a.validatedPath(c.Argument(i), pa.prop)
				if err != nil {
					return js.Value{}, err
				}
				args[i] = p
			}
			return a.promised(op, awaitAt(await, c.This), a.none, args...)
		})
	}
}

func (a *api) pRm(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		a.at(sPRmPath)
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPRmOptions)
		o, err := a.rmdirOptions(c.Argument(1), true)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("rm", awaited{}, a.none, p, o.recursive, o.force, o.maxRetries, o.retryDelay)
	})
}

func (a *api) pRmdir(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		a.at(sPRmdirPath)
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		mode, o, err := a.rmdirMode(c.Argument(1), rmdirStat, false, &pRmdirAt)
		if err != nil {
			return js.Value{}, err
		}
		chain := []awaited{awaitAt(sPStat, js.Value{}), awaitAt(sPRmdirStat, c.This), awaitAt(sPRmdir, c.This)}
		return a.promisedVia("rmdir", chain, func(chain []awaited, werr error) []awaited {
			switch {
			case mode == rmdirPlain:
				return chain[2:]
			case failedIn(werr, "stat"):
				return chain[:2]
			case failedIn(werr, "rmdir"):
				return chain[2:]
			}
			return nil
		}, a.none, p, mode, o.maxRetries, o.retryDelay)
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
			a.at(sPMkdirRecursiveOpt)
			rec, err := options.Get("recursive")
			if err != nil {
				return js.Value{}, err
			}
			if !rec.IsUndefined() {
				recursive = rec
			}
			a.at(sPMkdirModeOpt)
			m, err := options.Get("mode")
			if err != nil {
				return js.Value{}, err
			}
			if !m.IsUndefined() {
				mode = m
			}
		}
		a.at(sPMkdirPath)
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPMkdirRecursive)
		if err := errors.ValidateBoolean(a.r, recursive, "options.recursive"); err != nil {
			return js.Value{}, err
		}
		a.at(sPMkdirMode)
		m, err := a.parseFileMode(mode, "mode", 0o777, true)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("mkdir", awaitAt(sPMkdir, c.This), func(res any) (js.Value, error) {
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
		a.at(sPReaddirOptions)
		o, err := a.getOptions(c.Argument(1), nil)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPReaddirCopy)
		if o, err = a.copyObject(o); err != nil {
			return js.Value{}, err
		}
		a.at(sPReaddirPath)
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
		chain := []awaited{awaitAt(sPReaddir, c.This)}
		which := func(chain []awaited, werr error) []awaited { return chain }
		if rec.ToBoolean() {
			// readdirRecursive's first read, or one of a directory it found, with or without types
			sub := sPReaddirTreeSub
			if types.ToBoolean() {
				sub = sPReaddirTreeSubTypes
			}
			chain = []awaited{awaitAt(sPReaddirTree, js.Value{}), awaitAt(sub, js.Value{})}
			which = func(chain []awaited, werr error) []awaited {
				var fe *fsError
				if stderrors.As(werr, &fe) && fe.path != p {
					return chain[1:]
				}
				return chain[:1]
			}
		}
		return a.promisedVia("readdir", chain, which, func(res any) (js.Value, error) { return a.readdirResult(res, o) },
			p, types.ToBoolean(), rec.ToBoolean(), true)
	})
}

// pEncodedSites are the calls of realpath, readlink or mkdtemp: getOptions, getValidatedPath,
// mkdtemp's warnOnNonPortableTemplate, and the await of the binding's promise.
type pEncodedSites struct{ options, path, warn, await fsite }

// pEncoded is realpath, readlink or mkdtemp: the options, the path named prop, and a string result
// in options.encoding.
func (a *api) pEncoded(op, prop string, at pEncodedSites, extra ...any) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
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
			enc, err := o.Get("encoding")
			if err != nil {
				return js.Value{}, err
			}
			enc = enc.Keep()
			return a.promised(op, awaitAt(at.await, c.This), func(res any) (js.Value, error) {
				s, _ := res.(string)
				return a.encodeResult(s, enc)
			}, append([]any{p}, extra...)...)
		})
	}
}

func (a *api) pSymlink(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		typ := c.Argument(2)
		a.at(sPSymlinkType)
		if err := errors.ValidateOneOf(a.r, typ, "type", a.val("dir"), a.val("file"), a.val("junction"), a.null(), js.Value{}); err != nil {
			return js.Value{}, err
		}
		a.at(sPSymlinkTarget)
		target, err := a.validatedPath(c.Argument(0), "target")
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPSymlinkPath)
		p, err := a.path(c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("symlink", awaitAt(sPSymlink, c.This), a.none, target, p, typ)
	})
}

// pStatSites are the calls of stat, lstat or statfs: getValidatedPath (none for statfs, whose
// binding takes the path as it is), the read of options.bigint, and the await.
type pStatSites struct{ path, bigint, await fsite }

var (
	pStatAt   = pStatSites{sPStatPath, sPStatBigint, sPStat}
	pLstatAt  = pStatSites{sPLstatPath, sPLstatBigint, sPLstat}
	pStatfsAt = pStatSites{sPStatfsBigint, sPStatfsBigint, sPStatfs}
)

func (a *api) pStat(op string, at pStatSites) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			a.at(at.path)
			p, err := a.path(c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			a.at(at.bigint)
			big, err := a.bigintOpt(c.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			return a.promised(op, awaitAt(at.await, c.This), func(res any) (js.Value, error) { return a.newStats(res.(statVals), big) }, p, true)
		})
	}
}

func (a *api) pStatfs(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		a.at(pStatfsAt.path)
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		a.at(pStatfsAt.bigint)
		big, err := a.bigintOpt(c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("statfs", awaitAt(pStatfsAt.await, c.This), func(res any) (js.Value, error) { return a.newStatFs(res.([]float64), big) }, p)
	})
}

func (a *api) pChmod(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		a.at(sPChmodPath)
		p, err := a.path(c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPChmodMode)
		m, err := a.parseFileMode(c.Argument(1), "mode", 0, false)
		if err != nil {
			return js.Value{}, err
		}
		return a.promised("chmod", awaitAt(sPChmod, c.This), a.none, p, m)
	})
}

// pLchmod is node's lchmod: fchmod of the link, opened O_WRONLY|O_SYMLINK, where there is
// O_SYMLINK.
func (a *api) pLchmod(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		sym, ok := oSymlink()
		if !ok {
			a.at(sPLchmodMissing)
			return js.Value{}, errors.Coded(a.r, "Error", "ERR_METHOD_NOT_IMPLEMENTED", "The lchmod() method is not implemented")
		}
		return a.pathOp(c.Argument(0), a.val(os.O_WRONLY|sym), js.Value{}, poChmod, false, c.This, c.Argument(1))
	})
}

// pChownSites are the calls of chown or lchown: getValidatedPath, the checks of uid and gid, and
// the await.
type pChownSites struct{ path, uid, gid, await fsite }

var (
	pChownAt  = pChownSites{sPChownPath, sPChownUid, sPChownGid, sPChown}
	pLchownAt = pChownSites{sPLchownPath, sPLchownUid, sPLchownGid, sPLchown}
)

func (a *api) pChown(op string, at pChownSites) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			a.at(at.path)
			p, err := a.path(c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			for i, name := range []string{"uid", "gid"} {
				a.at([]fsite{at.uid, at.gid}[i])
				if err := errors.ValidateIntegerIn(a.r, c.Argument(1+i), name, -1, kMaxUserId); err != nil {
					return js.Value{}, err
				}
			}
			return a.promised(op, awaitAt(at.await, c.This), a.none, p, c.Argument(1), c.Argument(2))
		})
	}
}

// pUtimesSites are the calls of utimes or lutimes: getValidatedPath, toUnixTimestamp of atime and
// of mtime, and the await.
type pUtimesSites struct{ path, atime, mtime, await fsite }

var (
	pUtimesAt  = pUtimesSites{sPUtimesPath, sPUtimesAtime, sPUtimesMtime, sPUtimes}
	pLutimesAt = pUtimesSites{sPLutimesPath, sPLutimesAtime, sPLutimesMtime, sPLutimes}
)

func (a *api) pUtimes(op string, at pUtimesSites) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return a.asyncFn(func() (js.Value, error) {
			a.at(at.path)
			p, err := a.path(c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			a.at(at.atime)
			atime, err := a.toUnixTimestamp(c.Argument(1), "time")
			if err != nil {
				return js.Value{}, err
			}
			a.at(at.mtime)
			mtime, err := a.toUnixTimestamp(c.Argument(2), "time")
			if err != nil {
				return js.Value{}, err
			}
			return a.promised(op, awaitAt(at.await, c.This), a.none, p, atime, mtime)
		})
	}
}

// openHandle is open(path, flags, mode)'s body, run in its frame with receiver this: a promise of a
// FileHandle.
func (a *api) openHandle(path, flags, mode, this js.Value) (js.Value, error) {
	p, f, m, err := a.openChecks(path, flags, mode)
	if err != nil {
		return js.Value{}, err
	}
	return a.promised("open", awaitAt(sPOpen, this), func(res any) (js.Value, error) {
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
		a.at(sPAppendFileCopy)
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
		a.at(sPAppendFileWrite)
		return inV(a, sPWriteFileOptions, js.Value{}, func() (js.Value, error) {
			return a.promisesWriteFile(js.Value{}, c.Argument(0), c.Argument(1), o)
		})
	})
}

// promisesWriteFile is writeFile(path, data, options)'s body, run in its frame with receiver this.
// A path and a view written without a signal are the binding's writeFile, which fails as node's
// steps of it do.
func (a *api) promisesWriteFile(this, path, data, options js.Value) (js.Value, error) {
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
	a.at(sPWriteFileFlush)
	if err := errors.ValidateBoolean(r, flush, "options.flush"); err != nil {
		return js.Value{}, err
	}
	if !data.IsArrayBufferView() {
		a.at(sPWriteFileIterable)
		iter, err := a.isCustomIterable(data)
		if err != nil {
			return js.Value{}, err
		}
		if !iter {
			a.at(sPWriteFileData)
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
			a.at(sPWriteFileFrom)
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
	a.at(sPWriteFileSignal)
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
		a.at(sPWriteFileHandle)
		return a.writeFileHandle(path, data, signal, enc)
	}
	a.at(sPWriteFileAborted)
	if err := a.throwIfAborted(signal); err != nil {
		return js.Value{}, err
	}
	mode, err := o.Get("mode")
	if err != nil {
		return js.Value{}, err
	}
	if signal.IsUndefined() && data.IsArrayBufferView() {
		a.at(sPWriteFileOpen)
		p, f, m, err := a.pOpenArgs(path, flag, mode)
		if err != nil {
			return js.Value{}, err
		}
		view, err := a.asBytes(data)
		if err != nil {
			return js.Value{}, err
		}
		// open's failure goes on to what awaits writeFile; the write's and the sync's go on from the
		// last await to it too, as V8 follows handleFdClose's then into writeFile's promise
		chain := []awaited{awaitAt(sPOpen, js.Value{}), awaitAt(sPWriteFile, this), awaitAt(sPWriteView, js.Value{}),
			awaitAt(sPWFHViewWrote, js.Value{}), awaitAt(sPFsync, js.Value{}), awaitAt(sPFsCall, js.Value{})}
		return a.promisedVia("writeFile", chain, func(chain []awaited, werr error) []awaited {
			switch {
			case failedIn(werr, "open"):
				return chain[:2]
			case failedIn(werr, "write"):
				return chain[2:4]
			case failedIn(werr, "fsync"):
				return chain[4:]
			}
			return nil
		}, a.none, p, view, f, m, flush.ToBoolean())
	}
	enc, err := o.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	return a.pathOp(path, flag, mode, poWrite, flush.ToBoolean(), this, data, signal, enc)
}

// pOpenArgs are the checks of fs/promises' open(path, flags, mode) called with no receiver, in its
// frame.
func (a *api) pOpenArgs(path, flags, mode js.Value) (p string, f, m int, err error) {
	err = a.in(sPOpenPath, js.Value{}, func() (err error) {
		p, f, m, err = a.openChecks(path, flags, mode)
		return err
	})
	return p, f, m, err
}

// openChecks are open(path, flags, mode)'s checks, in its frame: the path, the flags and the mode.
func (a *api) openChecks(path, flags, mode js.Value) (string, int, int, error) {
	a.at(sPOpenPath)
	p, err := a.path(path)
	if err != nil {
		return "", 0, 0, err
	}
	a.at(sPOpenFlags)
	f, err := a.stringToFlags(flags, "flags")
	if err != nil {
		return "", 0, 0, err
	}
	a.at(sPOpenMode)
	m, err := a.parseFileMode(mode, "mode", 0o666, true)
	if err != nil {
		return "", 0, 0, err
	}
	return p, f, m, nil
}

// promisesReadFile is readFile(path, options)'s body, run in its frame with receiver this. A path
// read without a signal is the binding's readFile, which fails as node's steps of it do.
func (a *api) promisesReadFile(this, path, options js.Value) (js.Value, error) {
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
		a.at(sPReadFileHandle)
		return a.readFileHandle(path, o)
	}
	signal, err := o.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	a.at(sPReadFileAborted)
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
		return a.pathOp(path, flag, a.val(0o666), poRead, false, this, o)
	}
	a.at(sPReadFileOpen)
	p, f, _, err := a.pOpenArgs(path, flag, a.val(0o666))
	if err != nil {
		return js.Value{}, err
	}
	enc = enc.Keep()
	// open's failure goes on to what awaits readFile, and so does readFileHandle's, through handleFdClose's
	// then
	chain := []awaited{awaitAt(sPOpen, js.Value{}), awaitAt(sPReadFile, this), throwAt(sPRFHTooLarge, js.Value{}),
		awaitAt(sPRFHRead, js.Value{})}
	return a.promisedVia("readFile", chain, func(chain []awaited, werr error) []awaited {
		var ce *codedError
		switch {
		case failedIn(werr, "open"):
			return chain[:2]
		case stderrors.As(werr, &ce):
			return chain[2:3]
		case failedIn(werr, "read"):
			return chain[3:]
		}
		return nil
	}, func(res any) (js.Value, error) {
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
	s.kGoAsync = m.Register(agen.Kind{Step: a.goAsyncStep})
	s.conts = map[int]func(ok bool, v js.Value) error{}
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
	if s.handleErrorFromBinding, err = r.NewScopedFunction("handleErrorFromBinding", func(c js.FunctionCall) (js.Value, error) {
		e := c.Argument(0)
		if err := a.recapture(e); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.Throw(e)
	}); err != nil {
		return err
	}
	s.handleErrorFromBinding = s.handleErrorFromBinding.Keep()
	if s.rejectWith, err = r.NewScopedMethod("", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.RejectPromise(c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	s.rejectWith = s.rejectWith.Keep()
	return nil
}

// The bodies a path machine runs on the FileHandle it opened.
const (
	poTruncate = iota
	poChmod
	poRead
	poWrite
)

// A path machine's fields: the handle, the receiver of the function it stands for, the body and
// its arguments, the handle's close as handleFdClose got it, and the body's completion.
const (
	poHandle = agen.MFields + iota
	poThis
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

// pathOpSites are where the function a path machine stands for calls open, awaits it, and calls its
// body on the handle.
type pathOpSites struct{ open, await, body fsite }

var pathOpAt = [...]pathOpSites{
	poTruncate: {sPTruncateOpen, sPTruncate, sPTruncateBody},
	poChmod:    {sPLchmodOpen, sPLchmod, sPLchmodBody},
	poRead:     {sPReadFileOpen, sPReadFile, sPReadFileBody},
	poWrite:    {sPWriteFileOpen, sPWriteFile, sPWriteFileBody},
}

// pathOp is `const fd = await open(path, flags, mode)` of the function called with this that body
// stands for, in its frame, and then handleFdClose of the body's promise on fd (handleFdSync's of it
// when flush).
func (a *api) pathOp(path, flags, mode js.Value, body int, flush bool, this js.Value, args ...js.Value) (js.Value, error) {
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
	if err := st.SetInternalField(poThis, this); err != nil {
		return js.Value{}, err
	}
	at := pathOpAt[body]
	a.at(at.open)
	open, err := inV(a, sPOpenPath, js.Value{}, func() (js.Value, error) {
		return a.openHandle(path, flags, mode, js.Value{})
	})
	if err != nil {
		if open, err = a.rejected(err); err != nil {
			return js.Value{}, err
		}
	}
	return agen.Field(st, agen.MPromise), m.AwaitAt(st, open, poOpened, a.site(at.await), this)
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
		p, err := inV(a, pathOpAt[agen.IntField(st, poBody)].body, agen.Field(st, poThis), func() (js.Value, error) {
			return a.pathOpBody(st, v)
		})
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
		return m.AwaitAt(st, p, poDone, js.FrameSite{}, js.Value{})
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

// readFileHandle is node's readFileHandle(filehandle, options), each step in its frame.
func (a *api) readFileHandle(h, options js.Value) (js.Value, error) {
	m := a.fh.m
	st, err := m.Async(a.fh.kReadFH, rfFields)
	if err != nil {
		return js.Value{}, err
	}
	p := agen.Field(st, agen.MPromise)
	if err := a.in(sPRFHSignal, js.Value{}, func() error { return a.readFHStart(st, h, options) }); err != nil {
		return p, m.EndErr(st, err)
	}
	return p, nil
}

// readFHAwait is readFileHandle's await at s of the binding's promise of op on the handle's fd.
func (a *api) readFHAwait(st js.Value, op string, s fsite, phase int, pick func(res any) (js.Value, error), args ...any) error {
	at := awaited{site: s, promise: agen.Field(st, agen.MPromise)}
	p, err := a.promised(op, at, pick, args...)
	if err != nil {
		return err
	}
	return a.fh.m.AwaitAt(st, p, phase, a.site(s), js.Value{})
}

func (a *api) readFHStart(st, h, options js.Value) error {
	signal, err := a.opt(options, "signal")
	if err != nil {
		return err
	}
	a.at(sPRFHEncoding)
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
		a.at(sPRFHDecoder)
		dec, err := a.stringDecoder(enc)
		if err != nil {
			return err
		}
		if err := st.SetInternalField(rfDecoder, dec); err != nil {
			return err
		}
	}
	a.at(sPRFHAborted)
	if err := a.throwIfAborted(signal); err != nil {
		return err
	}
	a.at(sPRFHStat)
	fdv, err := h.Get("fd")
	if err != nil {
		return err
	}
	fd, err := a.fd(fdv)
	if err != nil {
		return err
	}
	return a.readFHAwait(st, "fstat", sPRFHStat, rfStat, func(res any) (js.Value, error) {
		f := res.(statVals)
		if uint32(f[1])&0o170000 != 0o100000 {
			return a.val(0), nil
		}
		return a.val(f.num(8)), nil
	}, fd)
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
		err = a.in(sPRFHStatAborted, js.Value{}, func() error { return a.readFHStat(st, v) })
	} else {
		err = a.in(sPRFHRead, js.Value{}, func() error { return a.readFHRead(st, v) })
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
		a.at(sPRFHTooLarge)
		e, err := a.errValue(fileTooLarge(int64(size)))
		if err != nil {
			return err
		}
		return a.r.Throw(e)
	}
	a.at(sPRFHAlloc)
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
	a.at(sPRFHNextAborted)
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
	a.at(sPRFHRead)
	fdv, err := agen.Field(st, rfHandle).Get("fd")
	if err != nil {
		return err
	}
	fd, err := fdv.ToInt32()
	if err != nil {
		return err
	}
	return a.readFHAwait(st, "read", sPRFHRead, rfRead, a.count, fd, agen.Field(st, rfBuffer), numField(st, rfOffset), length, -1)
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
			a.at(sPRFHLast)
			if buf, err = a.invoke(buf, "subarray", a.val(0), a.val(check)); err != nil {
				return err
			}
		}
		if !enc.ToBoolean() {
			if noSize && !single {
				if err := a.push(parts, buf); err != nil {
					return err
				}
				a.at(sPRFHConcat)
				all, err := a.fh.bufferConcat.Call(a.fh.bufferCtor, parts, a.val(total))
				if err != nil {
					return err
				}
				return m.End(st, agen.Normal(all))
			}
			return m.End(st, agen.Normal(buf))
		}
		if single {
			a.at(sPRFHToString)
			s, err := a.invoke(buf, "toString", enc)
			if err != nil {
				return err
			}
			return m.End(st, agen.Normal(s))
		}
		a.at(sPRFHEnd)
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
		a.at(sPRFHPart)
		if read, err = a.invoke(buf, "subarray", a.val(0), a.val(n)); err != nil {
			return err
		}
	}
	switch {
	case enc.ToBoolean():
		a.at(sPRFHDecode)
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
		a.at(sPRFHChunkAlloc)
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

// writeFileHandle is node's writeFileHandle(filehandle, data, signal, encoding), each step in its
// frame.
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
	if err := a.in(sPWFHAborted, js.Value{}, func() error { return a.writeFHStart(st, data) }); err != nil {
		return p, m.EndErr(st, err)
	}
	return p, nil
}

// writeFHNext is the for await's next chunk, awaited where node's for await awaits it.
func (a *api) writeFHNext(st js.Value) error {
	a.at(sPWFHNext)
	if err := a.r.AsyncFrame(st, a.site(sPWFHNext), js.Value{}, agen.Field(st, agen.MPromise)); err != nil {
		return err
	}
	return a.fh.m.IterNext(st, wfIter, js.Value{}, false, wfNext)
}

func (a *api) writeFHStart(st, data js.Value) error {
	m := a.fh.m
	if err := a.throwIfAborted(agen.Field(st, wfSignal)); err != nil {
		return err
	}
	a.at(sPWFHIterable)
	iter, err := a.isCustomIterable(data)
	if err != nil {
		return err
	}
	if iter {
		a.at(sPWFHNext)
		if err := m.GetAsyncIterator(st, wfIter, data, false); err != nil {
			return err
		}
		return a.writeFHNext(st)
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
	a.at(sPWFHViewAborted)
	if err := a.throwIfAborted(agen.Field(st, wfSignal)); err != nil {
		return err
	}
	remaining := numField(st, wfRemaining)
	a.at(sPWFHViewWrite)
	p, err := a.hWrite(agen.Field(st, wfHandle), []js.Value{agen.Field(st, wfData), agen.Field(st, wfOffset),
		a.val(math.Min(kWriteFileMaxChunkSize, remaining))})
	if err != nil {
		if p, err = a.rejected(err); err != nil {
			return err
		}
	}
	return a.fh.m.AwaitAt(st, p, wfViewWrote, a.site(sPWFHViewWrote), js.Value{})
}

// writeFHResumed is where writeFileHandle resumes at phase.
var writeFHResumed = [...]fsite{wfNext: sPWFHNext, wfWrote: sPWFHChunkWrote, wfViewWrote: sPWFHViewWrote, wfClosed: sPWFHNext}

func (a *api) writeFHStep(st js.Value, phase int, ok bool, v js.Value) error {
	return a.in(writeFHResumed[phase], js.Value{}, func() error { return a.writeFHResume(st, phase, ok, v) })
}

// bytesWritten is a write's { bytesWritten }.
func bytesWritten(res js.Value) (float64, error) {
	v, err := res.Get("bytesWritten")
	if err != nil {
		return 0, err
	}
	return v.ToNumber()
}

func (a *api) writeFHResume(st js.Value, phase int, ok bool, v js.Value) error {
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
	if err := a.writeFHNext(st); err != nil {
		return m.EndErr(st, err)
	}
	return nil
}

// writeFHChunk is the for await's body for chunk buf, up to its first write; next when there is
// nothing to write.
func (a *api) writeFHChunk(st, buf js.Value) (bool, error) {
	a.at(sPWFHChunkAborted)
	if err := a.throwIfAborted(agen.Field(st, wfSignal)); err != nil {
		return false, err
	}
	toWrite := buf
	if !buf.IsArrayBufferView() {
		enc := agen.Field(st, wfEncoding)
		if !enc.ToBoolean() {
			enc = a.val("utf8")
		}
		a.at(sPWFHFrom)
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
	a.at(sPWFHChunkWrite)
	p, err := a.hWrite(agen.Field(st, wfHandle), []js.Value{toWrite, a.val(total - remaining),
		a.val(math.Min(kWriteFileMaxChunkSize, remaining))})
	if err != nil {
		if p, err = a.rejected(err); err != nil {
			return false, err
		}
	}
	return false, a.fh.m.AwaitAt(st, p, wfWrote, a.site(sPWFHChunkWrote), js.Value{})
}

func (a *api) writeFHWrote(st, res js.Value) (bool, error) {
	n, err := bytesWritten(res)
	if err != nil {
		return false, err
	}
	if err := st.SetInternalFieldNumber(wfRemaining, numField(st, wfRemaining)-n); err != nil {
		return false, err
	}
	a.at(sPWFHWroteAborted)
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
