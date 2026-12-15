package fs

import (
	"github.com/samyfodil/warp/js"
)

// cp.js: its async functions as callAsync's, awaiting where node's do; its plain functions in their
// frames, returning the promises of the ones they call. What a continuation uses later is kept.

func keep(vs ...*js.Value) {
	for _, v := range vs {
		*v = v.Keep()
	}
}

func (w *cpWalk) cpFn(src, dest js.Value) (js.Value, error) {
	keep(&src, &dest)
	a := w.a
	return a.callAsync(sCpFnCheckPaths, func(f asyncCall) error {
		p, err := w.checkPaths(src, dest)
		if err != nil {
			return err
		}
		return f.then(p, sCpFnAwaitCheckPaths, func(stats js.Value) error {
			srcStat, err := stats.Get("srcStat")
			if err != nil {
				return err
			}
			destStat, err := stats.Get("destStat")
			if err != nil {
				return err
			}
			skipped, err := stats.Get("skipped")
			if err != nil {
				return err
			}
			if skipped.ToBoolean() {
				return f.ret(js.Value{})
			}
			keep(&destStat)
			a.at(sCpFnParentPaths)
			p, err := w.checkParentPaths(src, srcStat, dest)
			if err != nil {
				return err
			}
			return f.then(p, sCpFnAwaitParentPaths, func(js.Value) error {
				return f.retAt(sCpFnParentDir, func() (js.Value, error) { return w.checkParentDir(destStat, src, dest) })
			})
		})
	})
}

func (w *cpWalk) checkPaths(src, dest js.Value) (js.Value, error) {
	keep(&src, &dest)
	return w.a.callAsync(sCpCheckFilter, func(f asyncCall) error {
		filter, err := w.opts.Get("filter")
		if err != nil {
			return err
		}
		if !filter.ToBoolean() {
			return w.checkStats(f, src, dest)
		}
		v, err := w.a.invoke(w.opts, "filter", src, dest)
		if err != nil {
			return err
		}
		return f.then(v, sCpCheckAwaitFilter, func(ok js.Value) error {
			if !ok.ToBoolean() {
				return w.pathsDone(f, nil)
			}
			return w.checkStats(f, src, dest)
		})
	})
}

// checkStats is checkPaths from its getStats on.
func (w *cpWalk) checkStats(f asyncCall, src, dest js.Value) error {
	a := w.a
	a.at(sCpCheckStats)
	p, err := w.getStats(src, dest)
	if err != nil {
		return err
	}
	return f.then(p, sCpCheckAwaitStats, func(stats js.Value) error {
		srcStat, err := stats.Get("0")
		if err != nil {
			return err
		}
		destStat, err := stats.Get("1")
		if err != nil {
			return err
		}
		if destStat.ToBoolean() {
			if same, err := areIdentical(srcStat, destStat); err != nil || same {
				if err != nil {
					return err
				}
				a.at(sCpCheckSame)
				return a.cpThrow("ERR_FS_CP_EINVAL", einval, "EINVAL", dest, "src and dest cannot be the same")
			}
			srcDir, err := w.is(srcStat, "isDirectory")
			if err != nil {
				return err
			}
			if srcDir {
				destDir, err := w.is(destStat, "isDirectory")
				if err != nil {
					return err
				}
				if !destDir {
					a.at(sCpCheckDirToFile)
					return a.cpThrow("ERR_FS_CP_DIR_TO_NON_DIR", eisdir, "EISDIR", dest,
						"cannot overwrite non-directory ", dest, " with directory ", src)
				}
			}
			if srcDir, err = w.is(srcStat, "isDirectory"); err != nil {
				return err
			}
			if !srcDir {
				destDir, err := w.is(destStat, "isDirectory")
				if err != nil {
					return err
				}
				if destDir {
					a.at(sCpCheckFileToDir)
					return a.cpThrow("ERR_FS_CP_NON_DIR_TO_DIR", enotdir, "ENOTDIR", dest,
						"cannot overwrite directory ", dest, " with non-directory ", src)
				}
			}
		}
		if dir, err := w.is(srcStat, "isDirectory"); err != nil || dir {
			if err != nil {
				return err
			}
			a.at(sCpCheckSubdirCall)
			if sub, err := w.isSrcSubdir(src, dest); err != nil || sub {
				if err != nil {
					return err
				}
				a.at(sCpCheckSubdir)
				return a.cpThrow("ERR_FS_CP_EINVAL", einval, "EINVAL", dest, "cannot copy ", src, " to a subdirectory of self ", dest)
			}
		}
		return w.pathsDone(f, []js.Value{srcStat, destStat})
	})
}

// pathsDone returns checkPaths' { __proto__: null, srcStat, destStat, skipped }, skipped without
// stats.
func (w *cpWalk) pathsDone(f asyncCall, stats []js.Value) error {
	o, err := w.a.r.NewObjectWithPrototype(w.a.null())
	if err != nil {
		return err
	}
	if stats != nil {
		if err := o.Set("srcStat", stats[0]); err != nil {
			return err
		}
		if err := o.Set("destStat", stats[1]); err != nil {
			return err
		}
	}
	if err := o.Set("skipped", stats == nil); err != nil {
		return err
	}
	return f.ret(o)
}

func (w *cpWalk) getStats(src, dest js.Value) (js.Value, error) {
	a := w.a
	return inV(a, sCpGetStatsSrc, js.Value{}, func() (js.Value, error) {
		dereference, err := w.flag("dereference")
		if err != nil {
			return js.Value{}, err
		}
		site, fn := sCpLstatFunc, w.fns.lstat
		if dereference {
			site, fn = sCpStatFunc, w.fns.stat
		}
		statFunc := func(file js.Value) (js.Value, error) {
			return inV(a, site, js.Value{}, func() (js.Value, error) {
				o, err := a.options("bigint", true)()
				if err != nil {
					return js.Value{}, err
				}
				return apply(fn, file, o)
			})
		}
		ps, err := statFunc(src)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sCpGetStatsDest)
		pd, err := statFunc(dest)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sCpGetStatsThen)
		if pd, err = a.r.PromiseThen(pd, js.Value{}, w.s.statMissing); err != nil {
			return js.Value{}, err
		}
		a.at(sCpGetStatsAll)
		arr, err := a.r.NewArray(ps, pd)
		if err != nil {
			return js.Value{}, err
		}
		return apply(w.s.promiseAll, arr)
	})
}

func (w *cpWalk) checkParentDir(destStat, src, dest js.Value) (js.Value, error) {
	keep(&destStat, &src, &dest)
	a := w.a
	return a.callAsync(sCpParentDirname, func(f asyncCall) error {
		destParent, err := apply(w.s.dirname, dest)
		if err != nil {
			return err
		}
		keep(&destParent)
		a.at(sCpParentExists)
		p, err := w.pathExists(destParent)
		if err != nil {
			return err
		}
		forCopy := func() (js.Value, error) { return w.getStatsForCopy(destStat, src, dest) }
		return f.then(p, sCpParentAwait, func(exists js.Value) error {
			if exists.ToBoolean() {
				return f.retAt(sCpParentCopy, forCopy)
			}
			a.at(sCpParentMkdir)
			o, err := a.options("recursive", true)()
			if err != nil {
				return err
			}
			p, err := apply(w.fns.mkdir, destParent, o)
			if err != nil {
				return err
			}
			return f.then(p, sCpParentAwaitDir, func(js.Value) error { return f.retAt(sCpParentMadeCopy, forCopy) })
		})
	})
}

func (w *cpWalk) pathExists(dest js.Value) (js.Value, error) {
	return inV(w.a, sCpExistsStat, js.Value{}, func() (js.Value, error) {
		p, err := apply(w.fns.stat, dest)
		if err != nil {
			return js.Value{}, err
		}
		w.a.at(sCpExistsThen)
		return w.a.r.PromiseThen(p, w.s.existsOK, w.s.existsErr)
	})
}

func (w *cpWalk) checkParentPaths(src, srcStat, dest js.Value) (js.Value, error) {
	keep(&src, &srcStat, &dest)
	a := w.a
	return a.callAsync(sCpPathsDirnameSrc, func(f asyncCall) error {
		srcParent, err := w.resolveDir(src, sCpPathsDirnameSrc, sCpPathsResolveSrc)
		if err != nil {
			return err
		}
		destParent, err := w.resolveDir(dest, sCpPathsDirnameDest, sCpPathsResolveDest)
		if err != nil {
			return err
		}
		if destParent.StrictEquals(srcParent) {
			return f.ret(js.Value{})
		}
		a.at(sCpPathsParse)
		parsed, err := apply(w.s.parse, destParent)
		if err != nil {
			return err
		}
		root, err := parsed.Get("root")
		if err != nil {
			return err
		}
		if destParent.StrictEquals(root) {
			return f.ret(js.Value{})
		}
		keep(&destParent)
		// the catch of the try around the stat's await
		missing := func(e js.Value) error {
			code, err := a.codeOf(e)
			switch {
			case err != nil:
				return err
			case code == "ENOENT":
				return f.ret(js.Value{})
			}
			return f.throw(e)
		}
		a.at(sCpPathsStat)
		o, err := a.options("bigint", true)()
		if err != nil {
			return err
		}
		p, err := apply(w.fns.stat, destParent, o)
		if err != nil {
			e, ok := caught(err)
			if !ok {
				return err
			}
			return missing(e)
		}
		return f.await(p, sCpPathsAwaitStat, func(ok bool, destStat js.Value) error {
			if !ok {
				return missing(destStat)
			}
			if same, err := areIdentical(srcStat, destStat); err != nil || same {
				if err != nil {
					return err
				}
				a.at(sCpPathsSubdir)
				return a.cpThrow("ERR_FS_CP_EINVAL", einval, "EINVAL", dest, "cannot copy ", src, " to a subdirectory of self ", dest)
			}
			return f.retAt(sCpPathsNext, func() (js.Value, error) { return w.checkParentPaths(src, srcStat, destParent) })
		})
	})
}

// resolveDir is resolve(dirname(p)), each call at its site.
func (w *cpWalk) resolveDir(p js.Value, dirname, resolve fsite) (js.Value, error) {
	w.a.at(dirname)
	d, err := apply(w.s.dirname, p)
	if err != nil {
		return js.Value{}, err
	}
	w.a.at(resolve)
	return apply(w.s.resolve, d)
}

func (w *cpWalk) getStatsForCopy(destStat, src, dest js.Value) (js.Value, error) {
	keep(&destStat, &src, &dest)
	a := w.a
	return a.callAsync(sCpForCopyStat, func(f asyncCall) error {
		dereference, err := w.flag("dereference")
		if err != nil {
			return err
		}
		statFn := w.fns.lstat
		if dereference {
			statFn = w.fns.stat
		}
		p, err := apply(statFn, src)
		if err != nil {
			return err
		}
		return f.then(p, sCpForCopyAwaitStat, func(srcStat js.Value) error {
			keep(&srcStat)
			dir, err := w.is(srcStat, "isDirectory")
			if err != nil {
				return err
			}
			if dir {
				recursive, err := w.flag("recursive")
				if err != nil {
					return err
				}
				if recursive {
					return f.retAt(sCpForCopyOnDir, func() (js.Value, error) { return w.onDir(srcStat, destStat, src, dest) })
				}
			}
			if dir, err = w.is(srcStat, "isDirectory"); err != nil || dir {
				if err != nil {
					return err
				}
				a.at(sCpForCopyIsDir)
				return a.cpThrow("ERR_FS_EISDIR", eisdir, "EISDIR", src, src, " is a directory (not copied)")
			}
			if file, err := w.isFile(srcStat); err != nil || file {
				if err != nil {
					return err
				}
				return f.retAt(sCpForCopyOnFile, func() (js.Value, error) { return w.onFile(srcStat, destStat, src, dest) })
			}
			for _, t := range []struct {
				method      string
				at          fsite
				code, parts string
			}{
				{"isSymbolicLink", sCpForCopyOnLink, "", ""},
				{"isSocket", sCpForCopySocket, "ERR_FS_CP_SOCKET", "cannot copy a socket file: "},
				{"isFIFO", sCpForCopyFIFO, "ERR_FS_CP_FIFO_PIPE", "cannot copy a FIFO pipe: "},
			} {
				is, err := w.is(srcStat, t.method)
				switch {
				case err != nil:
					return err
				case !is:
					continue
				case t.code == "":
					return f.retAt(t.at, func() (js.Value, error) { return w.onLink(destStat, src, dest) })
				}
				a.at(t.at)
				return a.cpThrow(t.code, einval, "EINVAL", dest, t.parts, dest)
			}
			a.at(sCpForCopyUnknown)
			return a.cpThrow("ERR_FS_CP_UNKNOWN", einval, "EINVAL", dest, "cannot copy an unknown file type: ", dest)
		})
	})
}

func (w *cpWalk) onFile(srcStat, destStat, src, dest js.Value) (js.Value, error) {
	return inV(w.a, sCpOnFileCopy, js.Value{}, func() (js.Value, error) {
		if !destStat.ToBoolean() {
			return w.copyFile(srcStat, src, dest)
		}
		w.a.at(sCpOnFileMay)
		return w.mayCopyFile(srcStat, src, dest)
	})
}

func (w *cpWalk) mayCopyFile(srcStat, src, dest js.Value) (js.Value, error) {
	keep(&srcStat, &src, &dest)
	a := w.a
	return a.callAsync(sCpMayUnlink, func(f asyncCall) error {
		force, err := w.flag("force")
		if err != nil {
			return err
		}
		if force {
			p, err := apply(w.fns.unlink, dest)
			if err != nil {
				return err
			}
			return f.then(p, sCpMayAwaitUnlink, func(js.Value) error {
				return f.retAt(sCpMayCopy, func() (js.Value, error) { return w.copyFile(srcStat, src, dest) })
			})
		}
		errorOnExist, err := w.flag("errorOnExist")
		if err != nil {
			return err
		}
		if errorOnExist {
			a.at(sCpMayExists)
			return a.cpThrow("ERR_FS_CP_EEXIST", eexist, "EEXIST", dest, dest, " already exists")
		}
		return f.ret(js.Value{})
	})
}

// copyFile is _copyFile.
func (w *cpWalk) copyFile(srcStat, src, dest js.Value) (js.Value, error) {
	keep(&srcStat, &src, &dest)
	return w.a.callAsync(sCpCopyFile, func(f asyncCall) error {
		mode, err := w.opts.Get("mode")
		if err != nil {
			return err
		}
		p, err := apply(w.fns.copyFile, src, dest, mode)
		if err != nil {
			return err
		}
		return f.then(p, sCpCopyAwaitFile, func(js.Value) error {
			preserve, err := w.flag("preserveTimestamps")
			if err != nil {
				return err
			}
			srcMode, err := srcStat.Get("mode")
			if err != nil {
				return err
			}
			if preserve {
				return f.retAt(sCpCopyTimes, func() (js.Value, error) { return w.handleTimestampsAndMode(srcMode, src, dest) })
			}
			return f.retAt(sCpCopyMode, func() (js.Value, error) { return w.setDestMode(dest, srcMode) })
		})
	})
}

func (w *cpWalk) handleTimestampsAndMode(srcMode, src, dest js.Value) (js.Value, error) {
	keep(&srcMode, &src, &dest)
	return w.a.callAsync(sCpTimesWritable, func(f asyncCall) error {
		next := func() error {
			return f.retAt(sCpTimesSet, func() (js.Value, error) { return w.setDestTimestampsAndMode(srcMode, src, dest) })
		}
		m, err := srcMode.ToInt32()
		if err != nil {
			return err
		}
		if m&0o200 != 0 {
			return next()
		}
		p, err := w.makeFileWritable(dest, srcMode)
		if err != nil {
			return err
		}
		return f.then(p, sCpTimesAwaitWritable, func(js.Value) error { return next() })
	})
}

func (w *cpWalk) makeFileWritable(dest, srcMode js.Value) (js.Value, error) {
	return inV(w.a, sCpWritable, js.Value{}, func() (js.Value, error) {
		m, err := srcMode.ToInt32()
		if err != nil {
			return js.Value{}, err
		}
		return w.setDestMode(dest, w.a.val(int(m|0o200)))
	})
}

func (w *cpWalk) setDestTimestampsAndMode(srcMode, src, dest js.Value) (js.Value, error) {
	keep(&srcMode, &dest)
	return w.a.callAsync(sCpTimesModeSet, func(f asyncCall) error {
		p, err := w.setDestTimestamps(src, dest)
		if err != nil {
			return err
		}
		return f.then(p, sCpTimesModeAwaitSet, func(js.Value) error {
			return f.retAt(sCpTimesModeMode, func() (js.Value, error) { return w.setDestMode(dest, srcMode) })
		})
	})
}

func (w *cpWalk) setDestMode(dest, srcMode js.Value) (js.Value, error) {
	return inV(w.a, sCpSetMode, js.Value{}, func() (js.Value, error) { return apply(w.fns.chmod, dest, srcMode) })
}

func (w *cpWalk) setDestTimestamps(src, dest js.Value) (js.Value, error) {
	keep(&dest)
	return w.a.callAsync(sCpSetTimesStat, func(f asyncCall) error {
		p, err := apply(w.fns.stat, src)
		if err != nil {
			return err
		}
		return f.then(p, sCpSetTimesAwaitStat, func(st js.Value) error {
			return f.retAt(sCpSetTimes, func() (js.Value, error) {
				atime, err := st.Get("atime")
				if err != nil {
					return js.Value{}, err
				}
				mtime, err := st.Get("mtime")
				if err != nil {
					return js.Value{}, err
				}
				return apply(w.fns.utimes, dest, atime, mtime)
			})
		})
	})
}

func (w *cpWalk) onDir(srcStat, destStat, src, dest js.Value) (js.Value, error) {
	return inV(w.a, sCpOnDirMake, js.Value{}, func() (js.Value, error) {
		if !destStat.ToBoolean() {
			mode, err := srcStat.Get("mode")
			if err != nil {
				return js.Value{}, err
			}
			return w.mkDirAndCopy(mode, src, dest)
		}
		w.a.at(sCpOnDirCopy)
		return w.copyDir(src, dest)
	})
}

func (w *cpWalk) mkDirAndCopy(srcMode, src, dest js.Value) (js.Value, error) {
	keep(&srcMode, &src, &dest)
	a := w.a
	return a.callAsync(sCpMkdir, func(f asyncCall) error {
		p, err := apply(w.fns.mkdir, dest)
		if err != nil {
			return err
		}
		return f.then(p, sCpMkdirAwait, func(js.Value) error {
			a.at(sCpMkdirCopy)
			p, err := w.copyDir(src, dest)
			if err != nil {
				return err
			}
			return f.then(p, sCpMkdirAwaitCopy, func(js.Value) error {
				return f.retAt(sCpMkdirMode, func() (js.Value, error) { return w.setDestMode(dest, srcMode) })
			})
		})
	})
}

// copyDir is a for await over opendir(src): an entry's failure closes the directory's iterator.
func (w *cpWalk) copyDir(src, dest js.Value) (js.Value, error) {
	keep(&src, &dest)
	a := w.a
	return a.callAsync(sCpDirOpen, func(f asyncCall) error {
		p, err := apply(w.fns.opendir, src)
		if err != nil {
			return err
		}
		return f.then(p, sCpDirAwaitOpen, func(dir js.Value) error {
			a.at(sCpDirNext)
			if err := a.fh.m.GetAsyncIterator(f.st, gaIter, dir, false); err != nil {
				return err
			}
			return w.copyEntries(f, src, dest)
		})
	})
}

// copyEntries is copyDir's loop from its next step.
func (w *cpWalk) copyEntries(f asyncCall, src, dest js.Value) error {
	a := w.a
	a.at(sCpDirNext)
	return f.next(sCpDirNext, func(res js.Value) error {
		done, name, err := a.fh.m.IterResult(res, false)
		if err != nil || done {
			if err != nil {
				return err
			}
			return f.ret(js.Value{})
		}
		fail := func(err error) error {
			if v, ok := caught(err); ok {
				return f.closeThrow(sCpDirNext, v)
			}
			return err
		}
		if name, err = a.member(name, "name"); err != nil {
			return fail(err)
		}
		a.at(sCpDirJoinSrc)
		srcItem, err := apply(w.s.join, src, name)
		if err != nil {
			return fail(err)
		}
		a.at(sCpDirJoinDest)
		destItem, err := apply(w.s.join, dest, name)
		if err != nil {
			return fail(err)
		}
		keep(&srcItem, &destItem)
		a.at(sCpDirCheck)
		p, err := w.checkPaths(srcItem, destItem)
		if err != nil {
			return fail(err)
		}
		return f.await(p, sCpDirAwaitCheck, func(ok bool, v js.Value) error {
			if !ok {
				return f.closeThrow(sCpDirNext, v)
			}
			destStat, err := v.Get("destStat")
			if err != nil {
				return fail(err)
			}
			skipped, err := v.Get("skipped")
			if err != nil {
				return fail(err)
			}
			if skipped.ToBoolean() {
				return w.copyEntries(f, src, dest)
			}
			a.at(sCpDirForCopy)
			p, err := w.getStatsForCopy(destStat, srcItem, destItem)
			if err != nil {
				return fail(err)
			}
			return f.await(p, sCpDirAwaitForCopy, func(ok bool, v js.Value) error {
				if !ok {
					return f.closeThrow(sCpDirNext, v)
				}
				return w.copyEntries(f, src, dest)
			})
		})
	})
}

func (w *cpWalk) onLink(destStat, src, dest js.Value) (js.Value, error) {
	keep(&destStat, &src, &dest)
	a := w.a
	return a.callAsync(sCpLinkReadSrc, func(f asyncCall) error {
		p, err := apply(w.fns.readlink, src)
		if err != nil {
			return err
		}
		return f.then(p, sCpLinkAwaitReadSrc, func(resolvedSrc js.Value) error {
			verbatim, err := w.flag("verbatimSymlinks")
			if err != nil {
				return err
			}
			if !verbatim {
				if resolvedSrc, err = w.absolute(src, resolvedSrc, sCpLinkIsAbsSrc, sCpLinkDirnameSrc, sCpLinkResolveSrc); err != nil {
					return err
				}
			}
			keep(&resolvedSrc)
			symlink := func(at fsite) error {
				return f.retAt(at, func() (js.Value, error) { return apply(w.fns.symlink, resolvedSrc, dest) })
			}
			if !destStat.ToBoolean() {
				return symlink(sCpLinkSymlinkNew)
			}
			// the catch of the try around readlink(dest)'s await
			caughtDest := func(e js.Value) error {
				code, err := a.codeOf(e)
				switch {
				case err != nil:
					return err
				case code == "EINVAL" || code == "UNKNOWN":
					return symlink(sCpLinkSymlinkOver)
				}
				return f.throw(e)
			}
			a.at(sCpLinkReadDest)
			p, err := apply(w.fns.readlink, dest)
			if err != nil {
				e, ok := caught(err)
				if !ok {
					return err
				}
				return caughtDest(e)
			}
			return f.await(p, sCpLinkAwaitReadDest, func(ok bool, resolvedDest js.Value) error {
				if !ok {
					return caughtDest(resolvedDest)
				}
				resolvedDest, err := w.absolute(dest, resolvedDest, sCpLinkIsAbsDest, sCpLinkDirnameDest, sCpLinkResolveDest)
				if err != nil {
					return err
				}
				a.at(sCpLinkSubdirCall)
				if sub, err := w.isSrcSubdir(resolvedSrc, resolvedDest); err != nil || sub {
					if err != nil {
						return err
					}
					a.at(sCpLinkSubdir)
					return a.cpThrow("ERR_FS_CP_EINVAL", einval, "EINVAL", dest,
						"cannot copy ", resolvedSrc, " to a subdirectory of self ", resolvedDest)
				}
				keep(&resolvedDest)
				a.at(sCpLinkStat)
				p, err := apply(w.fns.stat, src)
				if err != nil {
					return err
				}
				return f.then(p, sCpLinkAwaitStat, func(srcStat js.Value) error {
					if dir, err := w.is(srcStat, "isDirectory"); err != nil || dir {
						if err != nil {
							return err
						}
						a.at(sCpLinkDirSubCall)
						if sub, err := w.isSrcSubdir(resolvedDest, resolvedSrc); err != nil || sub {
							if err != nil {
								return err
							}
							a.at(sCpLinkOverDir)
							return a.cpThrow("ERR_FS_CP_SYMLINK_TO_SUBDIRECTORY", einval, "EINVAL", dest,
								"cannot overwrite ", resolvedDest, " with ", resolvedSrc)
						}
					}
					return f.retAt(sCpLinkCopy, func() (js.Value, error) { return w.copyLink(resolvedSrc, dest) })
				})
			})
		})
	})
}

func (w *cpWalk) copyLink(resolvedSrc, dest js.Value) (js.Value, error) {
	keep(&resolvedSrc, &dest)
	return w.a.callAsync(sCpCopyLinkUnlink, func(f asyncCall) error {
		p, err := apply(w.fns.unlink, dest)
		if err != nil {
			return err
		}
		return f.then(p, sCpCopyLinkAwaitUnlink, func(js.Value) error {
			return f.retAt(sCpCopyLinkSymlink, func() (js.Value, error) { return apply(w.fns.symlink, resolvedSrc, dest) })
		})
	})
}
