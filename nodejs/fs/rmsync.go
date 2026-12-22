package fs

import (
	"errors"
	iofs "io/fs"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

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
