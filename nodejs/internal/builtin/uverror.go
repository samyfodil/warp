package builtin

import (
	"errors"
	"os"
	"syscall"

	"github.com/samyfodil/warp/js"
)

// errCode is the libuv code for a read or write error, which the JS side turns into node's error.
func errCode(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		if code, ok := errnoUVCode(errno); ok {
			return code
		}
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "ENOENT"
	case errors.Is(err, os.ErrExist):
		return "EEXIST"
	case errors.Is(err, os.ErrPermission):
		return "EACCES"
	case errors.Is(err, os.ErrClosed):
		return "EBADF"
	case errors.Is(err, syscall.EPIPE):
		return "EPIPE"
	}
	return "EIO"
}

// UVError is err as libuv reports it: its code, its (negative) number and its uv_strerror text.
func UVError(err error) (code string, errno int, msg string) {
	code = errCode(err)
	errno, _ = UVErrno(code)
	return code, errno, UVMessage(code)
}

// UVException throws node's UVException (lib/internal/errors.js) for err from syscall, with the path and
// destination when given.
func UVException(r *js.Runtime, err error, syscall, path, dest string) error {
	errs, rerr := Require(r, "internal/errors")
	if rerr != nil {
		return rerr
	}
	ctor, rerr := errs.Get("UVException")
	if rerr != nil {
		return rerr
	}
	code, errno, _ := UVError(err)
	ctx, rerr := r.NewObject()
	if rerr != nil {
		return rerr
	}
	fields := []struct {
		k string
		v any
	}{{"errno", errno}, {"code", code}, {"syscall", syscall}}
	if path != "" {
		fields = append(fields, struct {
			k string
			v any
		}{"path", path})
	}
	if dest != "" {
		fields = append(fields, struct {
			k string
			v any
		}{"dest", dest})
	}
	for _, f := range fields {
		if rerr := ctx.Set(f.k, f.v); rerr != nil {
			return rerr
		}
	}
	e, rerr := r.New(ctor, ctx)
	if rerr != nil {
		return rerr
	}
	return r.Throw(e)
}
