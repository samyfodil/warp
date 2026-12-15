package fs

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// cp-sync.js, each of its functions in its frame, over the binding's cpSyncCheckPaths.

func (w *cpWalk) cpSyncFn(src, dest js.Value) error {
	a := w.a
	return a.in(sCpsFilter, js.Value{}, func() error {
		if ok, err := w.filterSync(sCpsFilter, sCpsFilterPromise, src, dest); err != nil || !ok {
			return err
		}
		a.at(sCpsCheckPaths)
		dereference, err := w.opts.Get("dereference")
		if err != nil {
			return err
		}
		recursive, err := w.opts.Get("recursive")
		if err != nil {
			return err
		}
		if err := a.cpSyncCheckPaths(src, dest, isTrue(dereference), isTrue(recursive)); err != nil {
			return err
		}
		a.at(sCpsGetStats)
		return w.getStatsSync(src, dest)
	})
}

func isTrue(v js.Value) bool { return v.IsBool() && v.ToBoolean() }

// filterSync is whether to copy src to dest: opts.filter(src, dest) called at site when there is a
// filter, a promise refused at refuse.
func (w *cpWalk) filterSync(site, refuse fsite, src, dest js.Value) (bool, error) {
	filter, err := w.opts.Get("filter")
	if err != nil || !filter.ToBoolean() {
		return err == nil, err
	}
	w.a.at(site)
	v, err := w.a.invoke(w.opts, "filter", src, dest)
	if err != nil {
		return false, err
	}
	if v.IsPromise() {
		w.a.at(refuse)
		return false, errors.InvalidReturnValue(w.a.r, "boolean", "filter", v)
	}
	return v.ToBoolean(), nil
}

func (w *cpWalk) getStatsSync(src, dest js.Value) error {
	a := w.a
	return a.in(sCpsStatSrc, js.Value{}, func() error {
		dereference, err := w.flag("dereference")
		if err != nil {
			return err
		}
		statSyncFn := w.fns.lstat
		if dereference {
			statSyncFn = w.fns.stat
		}
		srcStat, err := apply(statSyncFn, src)
		if err != nil {
			return err
		}
		a.at(sCpsStatDest)
		o, err := a.options("bigint", true, "throwIfNoEntry", false)()
		if err != nil {
			return err
		}
		destStat, err := apply(statSyncFn, dest, o)
		if err != nil {
			return err
		}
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
				a.at(sCpsOnDir)
				return w.onDirSync(srcStat, destStat, src, dest)
			}
		}
		if file, err := w.isFile(srcStat); err != nil || file {
			if err != nil {
				return err
			}
			a.at(sCpsOnFile)
			return w.onFileSync(srcStat, destStat, src, dest)
		}
		if link, err := w.is(srcStat, "isSymbolicLink"); err != nil || link {
			if err != nil {
				return err
			}
			verbatim, err := w.opts.Get("verbatimSymlinks")
			if err != nil {
				return err
			}
			a.at(sCpsOnLink)
			return w.onLinkSync(destStat, src, dest, verbatim)
		}
		a.at(sCpsUnreachable)
		return a.in(sAssertFail, js.Value{}, func() error { return a.internalAssertion("Unreachable code") })
	})
}

func (w *cpWalk) onFileSync(srcStat, destStat, src, dest js.Value) error {
	return w.a.in(sCpsOnFileCopy, js.Value{}, func() error {
		if !destStat.ToBoolean() {
			return w.copyFileSync(srcStat, src, dest)
		}
		w.a.at(sCpsOnFileMay)
		return w.mayCopyFileSync(srcStat, src, dest)
	})
}

func (w *cpWalk) mayCopyFileSync(srcStat, src, dest js.Value) error {
	a := w.a
	return a.in(sCpsMayUnlink, js.Value{}, func() error {
		force, err := w.flag("force")
		if err != nil {
			return err
		}
		if force {
			if _, err := apply(w.fns.unlink, dest); err != nil {
				return err
			}
			a.at(sCpsMayCopy)
			return w.copyFileSync(srcStat, src, dest)
		}
		errorOnExist, err := w.flag("errorOnExist")
		if err != nil || !errorOnExist {
			return err
		}
		a.at(sCpsMayExists)
		return a.cpThrow("ERR_FS_CP_EEXIST", eexist, "EEXIST", dest, dest, " already exists")
	})
}

func (w *cpWalk) copyFileSync(srcStat, src, dest js.Value) error {
	a := w.a
	return a.in(sCpsCopyFile, js.Value{}, func() error {
		mode, err := w.opts.Get("mode")
		if err != nil {
			return err
		}
		if _, err := apply(w.fns.copyFile, src, dest, mode); err != nil {
			return err
		}
		preserve, err := w.flag("preserveTimestamps")
		if err != nil {
			return err
		}
		if preserve {
			srcMode, err := srcStat.Get("mode")
			if err != nil {
				return err
			}
			a.at(sCpsCopyTimestamps)
			if err := w.handleTimestampsSync(srcMode, src, dest); err != nil {
				return err
			}
		}
		srcMode, err := srcStat.Get("mode")
		if err != nil {
			return err
		}
		a.at(sCpsCopyMode)
		return w.setDestModeSync(dest, srcMode)
	})
}

func (w *cpWalk) handleTimestampsSync(srcMode, src, dest js.Value) error {
	a := w.a
	return a.in(sCpsTimesWritable, js.Value{}, func() error {
		m, err := srcMode.ToInt32()
		if err != nil {
			return err
		}
		if m&0o200 == 0 {
			if err := w.makeFileWritableSync(dest, srcMode); err != nil {
				return err
			}
		}
		a.at(sCpsTimesSet)
		return w.setDestTimestampsSync(src, dest)
	})
}

func (w *cpWalk) makeFileWritableSync(dest, srcMode js.Value) error {
	return w.a.in(sCpsWritable, js.Value{}, func() error {
		m, err := srcMode.ToInt32()
		if err != nil {
			return err
		}
		return w.setDestModeSync(dest, w.a.val(int(m|0o200)))
	})
}

func (w *cpWalk) setDestModeSync(dest, srcMode js.Value) error {
	return w.a.in(sCpsSetMode, js.Value{}, func() error {
		_, err := apply(w.fns.chmod, dest, srcMode)
		return err
	})
}

func (w *cpWalk) setDestTimestampsSync(src, dest js.Value) error {
	a := w.a
	return a.in(sCpsSetTimesStat, js.Value{}, func() error {
		st, err := apply(w.fns.stat, src)
		if err != nil {
			return err
		}
		a.at(sCpsSetTimes)
		atime, err := st.Get("atime")
		if err != nil {
			return err
		}
		mtime, err := st.Get("mtime")
		if err != nil {
			return err
		}
		_, err = apply(w.fns.utimes, dest, atime, mtime)
		return err
	})
}

func (w *cpWalk) onDirSync(srcStat, destStat, src, dest js.Value) error {
	return w.a.in(sCpsOnDirMake, js.Value{}, func() error {
		if !destStat.ToBoolean() {
			mode, err := srcStat.Get("mode")
			if err != nil {
				return err
			}
			return w.mkDirAndCopySync(mode, src, dest)
		}
		w.a.at(sCpsOnDirCopy)
		return w.copyDirSync(src, dest)
	})
}

func (w *cpWalk) mkDirAndCopySync(srcMode, src, dest js.Value) error {
	a := w.a
	return a.in(sCpsMkdir, js.Value{}, func() error {
		if _, err := apply(w.fns.mkdir, dest); err != nil {
			return err
		}
		a.at(sCpsMkdirCopy)
		if err := w.copyDirSync(src, dest); err != nil {
			return err
		}
		a.at(sCpsMkdirMode)
		return w.setDestModeSync(dest, srcMode)
	})
}

// copyDirSync reads opendirSync(src) to its end, each entry in a handle scope of its own, and
// closes it whatever happens.
func (w *cpWalk) copyDirSync(src, dest js.Value) error {
	a := w.a
	return a.in(sCpsOpendir, js.Value{}, func() error {
		dir, err := apply(w.fns.opendir, src)
		if err != nil {
			return err
		}
		for done := false; err == nil && !done; {
			err = a.r.HandleScope(func() error {
				a.at(sCpsReadSync)
				dirent, err := a.invoke(dir, "readSync")
				if err != nil || dirent.IsNull() {
					done = true
					return err
				}
				return w.entrySync(dirent, src, dest)
			})
		}
		a.at(sCpsCloseSync)
		if _, cerr := a.invoke(dir, "closeSync"); cerr != nil {
			return cerr
		}
		return err
	})
}

func (w *cpWalk) entrySync(dirent, src, dest js.Value) error {
	a := w.a
	name, err := a.member(dirent, "name")
	if err != nil {
		return err
	}
	a.at(sCpsJoinSrc)
	srcItem, err := apply(w.s.join, src, name)
	if err != nil {
		return err
	}
	a.at(sCpsJoinDest)
	destItem, err := apply(w.s.join, dest, name)
	if err != nil {
		return err
	}
	if ok, err := w.filterSync(sCpsDirFilter, sCpsDirFilterPromise, srcItem, destItem); err != nil || !ok {
		return err
	}
	a.at(sCpsDirGetStats)
	return w.getStatsSync(srcItem, destItem)
}

func (w *cpWalk) onLinkSync(destStat, src, dest, verbatimSymlinks js.Value) error {
	a := w.a
	return a.in(sCpsReadlinkSrc, js.Value{}, func() error {
		resolvedSrc, err := apply(w.fns.readlink, src)
		if err != nil {
			return err
		}
		if !verbatimSymlinks.ToBoolean() {
			if resolvedSrc, err = w.absolute(src, resolvedSrc, sCpsIsAbsSrc, sCpsDirnameSrc, sCpsResolveSrc); err != nil {
				return err
			}
		}
		symlink := func(at fsite) error {
			a.at(at)
			_, err := apply(w.fns.symlink, resolvedSrc, dest)
			return err
		}
		if !destStat.ToBoolean() {
			return symlink(sCpsSymlinkNew)
		}
		a.at(sCpsReadlinkDest)
		resolvedDest, err := apply(w.fns.readlink, dest)
		if err != nil {
			code, ok, cerr := a.caughtCode(err)
			switch {
			case cerr != nil:
				return cerr
			case ok && (code == "EINVAL" || code == "UNKNOWN"):
				return symlink(sCpsSymlinkOver)
			}
			return err
		}
		if resolvedDest, err = w.absolute(dest, resolvedDest, sCpsIsAbsDest, sCpsDirnameDest, sCpsResolveDest); err != nil {
			return err
		}
		a.at(sCpsSubdir)
		if sub, err := w.isSrcSubdir(resolvedSrc, resolvedDest); err != nil || sub {
			if err != nil {
				return err
			}
			a.at(sCpsLinkSubdir)
			return a.cpThrow("ERR_FS_CP_EINVAL", einval, "EINVAL", dest,
				"cannot copy ", resolvedSrc, " to a subdirectory of self ", resolvedDest)
		}
		a.at(sCpsLinkStat)
		st, err := apply(w.fns.stat, dest)
		if err != nil {
			return err
		}
		if dir, err := w.is(st, "isDirectory"); err != nil || dir {
			if err != nil {
				return err
			}
			a.at(sCpsLinkDirSub)
			if sub, err := w.isSrcSubdir(resolvedDest, resolvedSrc); err != nil || sub {
				if err != nil {
					return err
				}
				a.at(sCpsLinkOverDir)
				return a.cpThrow("ERR_FS_CP_SYMLINK_TO_SUBDIRECTORY", einval, "EINVAL", dest,
					"cannot overwrite ", resolvedDest, " with ", resolvedSrc)
			}
		}
		a.at(sCpsCopyLink)
		return w.copyLinkSync(resolvedSrc, dest)
	})
}

func (w *cpWalk) copyLinkSync(resolvedSrc, dest js.Value) error {
	a := w.a
	return a.in(sCpsCopyLinkUnlink, js.Value{}, func() error {
		if _, err := apply(w.fns.unlink, dest); err != nil {
			return err
		}
		a.at(sCpsCopyLinkSymlink)
		_, err := apply(w.fns.symlink, resolvedSrc, dest)
		return err
	})
}

func isDir(s statVals) bool { return s[1]&sIFMT == sIFDIR }

// fsPath is the std::filesystem path cpSyncCheckPaths makes of p: on Windows its namespaced form
// with backslashes (make_preferred).
func (b *binding) fsPath(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	return strings.ReplaceAll(b.st.NamespacedPath(p), "/", `\`)
}

// equivalent is std::filesystem::equivalent: the two paths, links followed, are one file.
func (b *binding) equivalent(p1, p2 string) bool {
	s1, err := b.statPath(p1, false)
	if err != nil {
		return false
	}
	s2, err := b.statPath(p2, false)
	return err == nil && s1[0] == s2[0] && s1[7] == s2[7]
}

func isFsSep(c byte) bool { return c == '/' || runtime.GOOS == "windows" && c == '\\' }

// fsRootLen is the length of p's root (root name, then root directory), std::filesystem's on this
// OS: MSVC's root names are a drive, \\?\ and its kin, and \\server.
func fsRootLen(p string) int {
	n := 0
	if runtime.GOOS == "windows" {
		switch {
		case len(p) < 2:
		case p[1] == ':' && ('A' <= p[0] && p[0] <= 'Z' || 'a' <= p[0] && p[0] <= 'z'):
			n = 2
		case !isFsSep(p[0]):
		case len(p) >= 4 && isFsSep(p[3]) && (len(p) == 4 || !isFsSep(p[4])) &&
			(isFsSep(p[1]) && (p[2] == '?' || p[2] == '.') || p[1] == '?' && p[2] == '?'):
			n = 3
		case len(p) >= 3 && isFsSep(p[1]) && !isFsSep(p[2]):
			n = 3
			for n < len(p) && !isFsSep(p[n]) {
				n++
			}
		}
	}
	for n < len(p) && isFsSep(p[n]) {
		n++
	}
	return n
}

// fsParent is std::filesystem::path::parent_path: p without its last element (the empty one after
// a trailing separator) and the separators before it; a root alone is its own parent.
func fsParent(p string) string {
	root := fsRootLen(p)
	i := len(p)
	for i > root && !isFsSep(p[i-1]) {
		i--
	}
	if i == len(p) && root == len(p) {
		return p
	}
	for i > root && isFsSep(p[i-1]) {
		i--
	}
	return p[:i]
}

// fsSame is std::filesystem::path's ==, which compares elements: separators in a row are one.
func fsSame(p, q string) bool {
	norm := func(s string) string {
		var sb strings.Builder
		for i := 0; i < len(s); i++ {
			if isFsSep(s[i]) && i > 0 && isFsSep(s[i-1]) {
				continue
			}
			sb.WriteByte(s[i])
		}
		return sb.String()
	}
	return norm(p) == norm(q)
}

func (a *api) nativeError(code, message string) error {
	return errors.Throw(errors.NewNativeError(a.r, "Error", code, message))
}

// cpSyncCheckPaths is the binding's: node's C++ refusals (a plain Error with a code) through its
// std::filesystem reading, which follows links without dereference and not with it; then dest's
// parent is made, whatever that meets.
func (a *api) cpSyncCheckPaths(srcV, destV js.Value, dereference, recursive bool) error {
	src, err := a.validatedPath(srcV, "src")
	if err != nil {
		return err
	}
	dest, err := a.validatedPath(destV, "dest")
	if err != nil {
		return err
	}
	b := a.b
	srcPath, destPath := b.fsPath(src), b.fsPath(dest)
	sst, err := b.statPath(srcPath, dereference)
	if err != nil {
		syscall := "lstat"
		if dereference {
			syscall = "stat"
		}
		return errors.Throw(jsError(a.r, wrap(err, syscall, src)))
	}
	dst, derr := b.statPath(destPath, dereference)
	srcType := sst[1] & sIFMT
	srcIsDir := srcType == sIFDIR || dereference && srcType == sIFLNK
	if derr == nil {
		destIsDir := isDir(dst)
		switch {
		case b.equivalent(srcPath, destPath):
			return a.nativeError("ERR_FS_CP_EINVAL", "src and dest cannot be the same "+destPath)
		case srcIsDir && !destIsDir:
			return a.nativeError("ERR_FS_CP_DIR_TO_NON_DIR", "Cannot overwrite non-directory "+srcPath+" with directory "+destPath)
		case !srcIsDir && destIsDir:
			return a.nativeError("ERR_FS_CP_NON_DIR_TO_DIR", "Cannot overwrite directory "+destPath+" with non-directory "+srcPath)
		}
	}
	srcDir := srcPath
	if sep := string(filepath.Separator); !strings.HasSuffix(srcDir, sep) {
		srcDir += sep
	}
	if srcIsDir && strings.HasPrefix(destPath, srcDir) {
		return a.nativeError("ERR_FS_CP_EINVAL", "Cannot copy "+srcDir+" to a subdirectory of self "+destPath)
	}
	// node's walk up dest's ancestors checks dest's own parent each time: once, unless that parent
	// is src's or a root.
	parent := fsParent(destPath)
	if !fsSame(fsParent(srcPath), parent) && fsParent(parent) != "" && !fsSame(fsParent(parent), parent) &&
		b.equivalent(srcPath, parent) {
		return a.nativeError("ERR_FS_CP_EINVAL", "Cannot copy "+srcDir+" to a subdirectory of self "+destPath)
	}
	if srcIsDir && !recursive {
		return a.nativeError("ERR_FS_EISDIR", "Recursive option not enabled, cannot copy a directory: "+srcDir)
	}
	switch srcType {
	case sIFSOCK:
		return a.nativeError("ERR_FS_CP_SOCKET", "Cannot copy a socket file: "+destPath)
	case sIFIFO:
		return a.nativeError("ERR_FS_CP_FIFO_PIPE", "Cannot copy a FIFO pipe: "+destPath)
	case sIFREG, sIFDIR, sIFLNK, sIFCHR, sIFBLK:
	default:
		return a.nativeError("ERR_FS_CP_UNKNOWN", "Cannot copy an unknown file type: "+destPath)
	}
	if _, err := b.statPath(parent, false); derr != nil || err != nil {
		b.mkdirp(parent, 0o777, false) // create_directories' error goes unread
	}
	return nil
}
