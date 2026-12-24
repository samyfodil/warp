package fs

import (
	"errors"
	"io"
	iofs "io/fs"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// removeAll is std::filesystem::remove_all of p, an absolute path, as the C++ library of node's
// build for this system removes it and everything under it: nil when p does not exist. libstdc++
// (Linux) removes depth first, in the order the system reads each directory, and stops at the first
// error. libc++ (macOS, the BSDs, Android) drops each entry's error, so only p's own open, read or
// removal reports one. MSVC's (Windows) tries p first, and removes read-only entries too.
func (b *binding) removeAll(p string) error {
	switch runtime.GOOS {
	case "linux":
		return b.removeAllFirst(p)
	case "windows":
		return b.removeAllMSVC(p)
	}
	return b.removeAllEach(p)
}

// removeAllMSVC is MSVC's remove_all: p deleted as it is, a file or an empty directory; a directory
// with entries is emptied first (removeDirMSVC).
func (b *binding) removeAllMSVC(p string) error {
	err := b.deleteEntry(p)
	if code, _ := hostos.WinError(err); code == 145 { // ERROR_DIR_NOT_EMPTY
		err = b.removeDirMSVC(p)
	}
	return err
}

// removeDirMSVC is MSVC's _Remove_all_dir: each entry of directory p in the order the system reads
// them, a directory (not a link to one) emptied and removed as p is, anything else deleted, until
// one fails; then p, tried again (ten times in all) while its entries' handles, closing, keep it.
// A name gone meanwhile is no failure.
func (b *binding) removeDirMSVC(p string) error {
	d, err := b.st.Host.FS.Open(p)
	if err == nil {
		err = entries(d, p, func(e string, ent iofs.DirEntry) error {
			if ent.IsDir() {
				return b.removeDirMSVC(e)
			}
			return b.deleteEntry(e)
		})
		d.Close()
	}
	if err != nil && !msvcNotFound(err) {
		return err
	}
	for range 10 {
		err = b.deleteEntry(p)
		if code, _ := hostos.WinError(err); code != 145 && code != 5 { // ERROR_DIR_NOT_EMPTY, ERROR_ACCESS_DENIED
			break
		}
	}
	return err
}

// deleteEntry is MSVC's std::filesystem::remove of p (hostos.Deleter), nil when p is not there.
func (b *binding) deleteEntry(p string) error {
	d, ok := b.st.Host.FS.(hostos.Deleter)
	var err error
	if ok {
		err = d.Delete(p)
	} else {
		err = b.st.Host.FS.Remove(p)
	}
	if msvcNotFound(err) {
		return nil
	}
	return err
}

// msvcNotFound is MSVC's __std_is_file_not_found: the errors of a name that is not there.
func msvcNotFound(err error) bool {
	if errors.Is(err, iofs.ErrNotExist) {
		return true
	}
	code, _ := hostos.WinError(err)
	switch code {
	case 2, 3, 53, 64, 123, 161, 267: // ERROR_FILE_NOT_FOUND, _PATH_NOT_FOUND, _BAD_NETPATH, _NETNAME_DELETED, _INVALID_NAME, _BAD_PATHNAME, _DIRECTORY
		return true
	}
	return false
}

func (b *binding) removeAllFirst(p string) error {
	fi, err := b.lstat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return b.removeEntry(p, false)
	}
	d, err := b.st.Host.FS.Open(p)
	if err != nil {
		return err
	}
	err = entries(d, p, func(e string, _ iofs.DirEntry) error { return b.removeAllFirst(e) })
	d.Close()
	if err != nil {
		return err
	}
	return b.removeEntry(p, true)
}

func (b *binding) removeAllEach(p string) error {
	fi, err := b.lstat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return b.removeEntry(p, false)
	}
	d, err := b.st.Host.FS.Open(p)
	if err != nil {
		return err
	}
	rerr := entries(d, p, func(e string, _ iofs.DirEntry) error {
		b.removeAllEach(e)
		return nil
	})
	d.Close()
	if err := b.removeEntry(p, true); err != nil {
		return err
	}
	return rerr
}

// entries calls fn on each entry of d, the directory p (its path and what the read told of it), in
// the order the system reads them, until fn fails.
func entries(d hostos.File, p string, fn func(string, iofs.DirEntry) error) error {
	for {
		ents, err := d.ReadDir(256)
		for _, e := range ents {
			if err := fn(filepath.Join(p, e.Name()), e); err != nil {
				return err
			}
		}
		switch {
		case err == io.EOF, err == nil && len(ents) == 0:
			return nil
		case err != nil:
			return err
		}
	}
}

// removeEntry is unlink(2) of p, or rmdir(2) for a directory, where the host tells them apart.
func (b *binding) removeEntry(p string, dir bool) error {
	u, ok := b.st.Host.FS.(hostos.Unlinker)
	switch {
	case !ok:
		return b.st.Host.FS.Remove(p)
	case dir:
		return u.Rmdir(p)
	}
	return u.Unlink(p)
}

// errc is the std::errc a removal's error compares equal to, of those node's RmSync tells apart.
type errc int

const (
	errcOther errc = iota
	errcNotPermitted
	errcNotEmpty
	errcNotDirectory
	errcPermissionDenied
	errcBusy
	errcTooManyFiles
	errcTooManyFilesInSystem
)

// rmRetries are a removal's maxRetries and retryDelay.
type rmRetries struct{ max, delay int }

// removeSync is node's RmSync removing path with fn: tried again, maxRetries times, while it fails
// with an error it may omit, i*retryDelay/1000 whole seconds after its i-th failure; nil once it
// succeeds or finds nothing left, else RmSync's error.
func (r rmRetries) removeSync(path string, fn func() error) error {
	for i := 1; ; i++ {
		err := fn()
		if err == nil || errors.Is(err, iofs.ErrNotExist) {
			return nil
		}
		c := rmErrc(err)
		switch c {
		case errcBusy, errcTooManyFiles, errcTooManyFilesInSystem, errcNotEmpty, errcNotPermitted:
			time.Sleep(time.Duration(i*r.delay/1000) * time.Second)
			if i <= r.max {
				continue
			}
		}
		return &rmSyncError{errc: c, err: err, path: path}
	}
}

// rmSyncError is the ErrnoException node's RmSync throws for the removal of path that failed with
// err: an errno (a C one, or UV_UNKNOWN) and its name, "<name>, <what>: <path> '<path>'", the path
// and the syscall, rm.
type rmSyncError struct {
	errc errc
	err  error
	path string
}

func (e *rmSyncError) Error() string { return "rm: " + e.err.Error() }

func (e *rmSyncError) toJS(r *js.Runtime) (js.Value, error) {
	p := nodehost.Of(r).ErrorPath(e.path)
	var code, what string
	switch e.errc {
	case errcNotPermitted:
		code, what = "EPERM", "Operation not permitted: "+p
	case errcNotEmpty:
		code, what = "ENOTEMPTY", "Directory not empty: "+p
	case errcNotDirectory:
		code, what = "ENOTDIR", "Not a directory: "+p
	case errcPermissionDenied:
		code, what = permissionDeniedCode, "Permission denied: "+p
	}
	errno, _ := builtin.ErrnoValue(code)
	if code == "" {
		errno, what = uvErrno("UNKNOWN"), "Unknown error: "+errorMessage(e.err)
	}
	o, err := r.NewError("Error", code+", "+what+" '"+p+"'")
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range [...]struct {
		k string
		v any
	}{{"errno", errno}, {"code", code}, {"path", p}, {"syscall", "rm"}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// errorMessage is std::error_code's message() for err: the C library's description of its errno,
// as Go's (a lowercase first letter aside), or on Windows the system's.
func errorMessage(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err.Error()
	}
	s := errno.Error()
	if c, n := utf8.DecodeRuneInString(s); c != utf8.RuneError {
		s = string(unicode.ToUpper(c)) + s[n:]
	}
	return s
}
