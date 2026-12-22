package fs

import (
	"errors"
	iofs "io/fs"
	"path/filepath"
	"runtime"
	"time"
)

// rimrafEnd is where node's rimraf ended: the completion of its last operation calling its callback
// at last (direct when it called rimraf's CB itself), its stats callback's (stats), depth
// directories below the path removed.
type rimrafEnd struct {
	last   fsite
	direct bool
	stats  bool
	depth  int
}

// frames are those the removal's callback runs under: the completion, rimraf's CB, and for each
// directory up from where the walk ended _rmchildren's callback of its child and its CB.
func (e rimrafEnd) frames() cbFrames {
	f := cbFrames{oncomplete: sOncomplete}
	if e.stats {
		f.oncomplete = sStatsOncompleteErr
	}
	if !e.direct {
		f.calls = append(f.calls, e.last)
	}
	f.calls = append(f.calls, sRimrafCB)
	for range e.depth {
		f.calls = append(f.calls, sRimrafChildFailed, sRimrafCB)
	}
	return f
}

// rimraf is node's rimraf (lib/internal/fs/rimraf.js), what fs.rm and a recursive fs.rmdir remove
// with when not synchronous: the error of the operation that failed, of the path it failed on.
// Where node removes a directory's children at once and the first to fail is its failure, this
// removes them in turn, each child failing after the first still tried.
func (b *binding) rimraf(path string, retry rmRetries) (rimrafEnd, error) {
	return b.rimrafRetried(path, retry, 0)
}

// rimrafRetried is rimraf's CB around _rimraf: tried again on a code it retries, retries*retryDelay
// ms after the retries-th failure; ENOENT is a removal.
func (b *binding) rimrafRetried(path string, retry rmRetries, depth int) (rimrafEnd, error) {
	for retries := 0; ; {
		end, err := b.rimrafPath(path, retry, depth)
		if err == nil {
			return end, nil
		}
		code, _ := uvCode(err)
		switch code {
		case "EBUSY", "EMFILE", "ENFILE", "ENOTEMPTY", "EPERM":
			if retries < retry.max {
				retries++
				time.Sleep(time.Duration(retries*retry.delay) * time.Millisecond)
				continue
			}
		case "ENOENT":
			return end, nil
		}
		return end, err
	}
}

// rimrafPath is _rimraf: a directory lstat finds is rmdir's, anything else unlink's, a directory
// it unlinks (EISDIR, or EPERM where that is how unlink refuses one) rmdir's.
func (b *binding) rimrafPath(path string, retry rmRetries, depth int) (rimrafEnd, error) {
	at := func(s fsite) rimrafEnd { return rimrafEnd{last: s, depth: depth} }
	var fi iofs.FileInfo
	p, err := b.st.Abs(path)
	if err == nil {
		fi, err = b.lstat(p)
	}
	switch {
	case err == nil && fi.IsDir():
		return b.rimrafDir(path, nil, retry, depth)
	case errors.Is(err, iofs.ErrNotExist):
		end := at(sRimrafGone)
		end.stats = true
		return end, nil
	case err != nil && runtime.GOOS == "windows" && uvCodeIs(err, "EPERM"):
		return b.rimrafWinEPERM(path, wrap(err, "lstat", path), retry, depth)
	}
	err = b.unlink(path)
	if err != nil {
		code, _ := uvCode(err)
		switch {
		case code == "ENOENT":
			return at(sRimrafUnlinkGone), nil
		case code == "EISDIR" || code == "EPERM" && runtime.GOOS != "windows":
			return b.rimrafDir(path, wrap(err, "unlink", path), retry, depth)
		case code == "EPERM":
			return b.rimrafWinEPERM(path, wrap(err, "unlink", path), retry, depth)
		}
	}
	return at(sRimrafUnlinked), wrap(err, "unlink", path)
}

// rimrafWinEPERM is fixWinEPERM: a path Windows refused made writable and removed again, its
// original error when that fails short of finding it gone.
func (b *binding) rimrafWinEPERM(path string, original error, retry rmRetries, depth int) (rimrafEnd, error) {
	end := rimrafEnd{last: sRimrafWinChmod, depth: depth}
	p, err := b.st.Abs(path)
	if err == nil {
		err = b.st.Host.FS.Chmod(p, 0o666)
	}
	if err != nil {
		return end, notMissing(err, original)
	}
	end = rimrafEnd{last: sRimrafWinStat, stats: true, depth: depth}
	fi, err := b.st.Host.FS.Stat(p)
	if err != nil {
		return end, notMissing(err, original)
	}
	if fi.IsDir() {
		return b.rimrafDir(path, original, retry, depth)
	}
	return rimrafEnd{direct: true, depth: depth}, wrap(b.unlink(path), "unlink", path)
}

// notMissing is fixWinEPERM's err.code === 'ENOENT' ? null : originalErr.
func notMissing(err, original error) error {
	if errors.Is(err, iofs.ErrNotExist) {
		return nil
	}
	return original
}

// rimrafDir is _rmdir: rmdir, and the children first when the directory is not empty; what is no
// directory fails with the error that sent it here.
func (b *binding) rimrafDir(path string, original error, retry rmRetries, depth int) (rimrafEnd, error) {
	err := rmdirErr(b.rmdir(path))
	if err != nil {
		code, _ := uvCode(err)
		switch code {
		case "ENOTEMPTY", "EEXIST", "EPERM":
			return b.rimrafChildren(path, retry, depth)
		case "ENOTDIR":
			return rimrafEnd{last: sRimrafNotDir, depth: depth}, original
		}
	}
	return rimrafEnd{last: sRimrafRemovedDir, depth: depth}, wrap(err, "rmdir", path)
}

// rimrafChildren is _rmchildren: each child rimraf's, then the directory rmdir's.
func (b *binding) rimrafChildren(path string, retry rmRetries, depth int) (rimrafEnd, error) {
	ents, err := b.readDir(path)
	if err != nil {
		return rimrafEnd{last: sRimrafScandirFailed, depth: depth}, wrap(err, "scandir", path)
	}
	var first error
	var end rimrafEnd
	for _, e := range ents {
		if cend, err := b.rimrafRetried(path+string(filepath.Separator)+e.Name(), retry, depth+1); err != nil && first == nil {
			first, end = err, cend
		}
	}
	if first != nil {
		return end, first
	}
	return rimrafEnd{direct: true, depth: depth}, wrap(rmdirErr(b.rmdir(path)), "rmdir", path)
}

func uvCodeIs(err error, code string) bool {
	c, _ := uvCode(err)
	return c == code
}
