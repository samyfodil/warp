package runtime

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// path_t (posixmodule.c): a path argument as path_converter fills it, the dir_fd converters and
// the checks of the combinations a function refuses. A program's file system is path-based, so a
// dir_fd resolves through the path the host names for the directory now (hostos.FdPather), as the
// working directory does.

type pathT struct {
	fn, arg           string
	nullable, allowFd bool
	obj               Value  // the argument, or what its __fspath__ returned
	narrow            string // the path's bytes, when given
	given             bool
	bytes             bool // given as bytes, so names come back as bytes
	fd                int  // the descriptor given in its place, -1 for none
}

func newPathT(fn, arg string, nullable, allowFd bool) *pathT {
	return &pathT{fn: fn, arg: arg, nullable: nullable, allowFd: allowFd, fd: -1}
}

// convert is path_converter.
func (r *Runtime) convertPath(p *pathT, v Value) error {
	p.obj, p.fd = v, -1
	if v.Kind == model.KNone && p.nullable {
		return nil
	}
	u := r.unwrap(v)
	isIndex := p.allowFd && r.indexable(v)
	isBytes := u.Kind == model.KBytes
	isStr := u.Kind == value.KindString
	if !isIndex && !isBytes && !isStr {
		f, ok := r.specialAny(v, "__fspath__")
		if !ok {
			return r.pathTypeError(p, v)
		}
		res, err := r.callSpecial(f, v)
		if err != nil {
			return err
		}
		u = r.unwrap(res)
		switch u.Kind {
		case value.KindString:
			isStr = true
		case model.KBytes:
			isBytes = true
		default:
			return raise("TypeError", "expected %s.__fspath__() to return str or bytes, not %s", r.typeName(v), r.typeName(res))
		}
		p.obj = res
	}
	var b string
	switch {
	case isStr:
		var err error
		if b, err = r.fsEncode(r.m.ReadString(mem.Ref(u.Payload))); err != nil {
			return err
		}
		// PyUnicode_FSConverter's own check, before path_converter's; Windows makes a wide string
		// instead, which path_converter checks.
		if strings.IndexByte(b, 0) >= 0 && r.platform() != "windows" {
			return raise("ValueError", "embedded null byte")
		}
	case isBytes:
		b, p.bytes = r.bytesOf(u), true
		// Windows decodes the bytes to its wide string (PyUnicode_DecodeFSDefaultAndSize), after
		// path_converter's check for a NUL.
		if r.platform() == "windows" && !utf8.ValidString(b) && strings.IndexByte(b, 0) < 0 {
			if _, _, err := r.decodeStr(utf8Decoder, b, "surrogatepass", true); err != nil {
				return r.uniErr(err)
			}
		}
	default:
		fd, err := r.fdConverter(v)
		p.fd = fd
		return err
	}
	if strings.IndexByte(b, 0) >= 0 {
		return raise("ValueError", "%sembedded null character in %s", p.prefix(), p.argName())
	}
	p.narrow, p.given = b, true
	return nil
}

func (p *pathT) prefix() string {
	if p.fn == "" {
		return ""
	}
	return p.fn + ": "
}

func (p *pathT) argName() string {
	if p.arg == "" {
		return "path"
	}
	return p.arg
}

func (r *Runtime) pathTypeError(p *pathT, v Value) error {
	kinds := "string, bytes or os.PathLike"
	switch {
	case p.allowFd && p.nullable:
		kinds = "string, bytes, os.PathLike, integer or None"
	case p.allowFd:
		kinds = "string, bytes, os.PathLike or integer"
	case p.nullable:
		kinds = "string, bytes, os.PathLike or None"
	}
	return raise("TypeError", "%s%s should be %s, not %s", p.prefix(), p.argName(), kinds, r.typeName(v))
}

// fdConverter is _fd_converter: an index that fits a C int.
func (r *Runtime) fdConverter(v Value) (int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	switch {
	case n.Sign() > 0 && (!n.IsInt64() || n.Int64() > 1<<31-1):
		return 0, raise("OverflowError", "fd is greater than maximum")
	case n.Sign() < 0 && (!n.IsInt64() || n.Int64() < -1<<31):
		return 0, raise("OverflowError", "fd is less than minimum")
	}
	return int(n.Int64()), nil
}

// dirFd is dir_fd_converter, or dir_fd_unavailable where the function has no *at() form: None
// (or a dir_fd not given) is defaultDirFd.
func (r *Runtime) dirFd(v Value, available bool) (int, error) {
	if v.Kind == 0 || v.Kind == model.KNone {
		return defaultDirFd, nil
	}
	if !r.indexable(v) {
		return 0, raise("TypeError", "argument should be integer or None, not %s", r.typeName(v))
	}
	fd, err := r.fdConverter(v)
	if err != nil {
		return 0, err
	}
	if !available && fd != defaultDirFd {
		return 0, raise("NotImplementedError", "dir_fd unavailable on this platform")
	}
	return fd, nil
}

// followSymlinks is a follow_symlinks argument, true when not given.
func (r *Runtime) followSymlinks(v Value) (bool, error) {
	if v.Kind == 0 {
		return true, nil
	}
	return r.truth(v)
}

func unavailableArg(fn, arg string) error {
	if fn != "" {
		fn += ": "
	}
	return raise("NotImplementedError", "%s%s unavailable on this platform", fn, arg)
}

// pathDirFdInvalid is path_and_dir_fd_invalid, dirFdFdInvalid dir_fd_and_fd_invalid,
// fdFollowInvalid fd_and_follow_symlinks_invalid and dirFdFollowInvalid
// dir_fd_and_follow_symlinks_invalid.
func pathDirFdInvalid(fn string, p *pathT, dirFd int) error {
	if !p.given && dirFd != defaultDirFd {
		return raise("ValueError", "%s: can't specify dir_fd without matching path", fn)
	}
	return nil
}

func dirFdFdInvalid(fn string, dirFd, fd int) error {
	if dirFd != defaultDirFd && fd != -1 {
		return raise("ValueError", "%s: can't specify both dir_fd and fd", fn)
	}
	return nil
}

func fdFollowInvalid(fn string, fd int, follow bool) error {
	if fd > 0 && !follow {
		return raise("ValueError", "%s: cannot use fd and follow_symlinks together", fn)
	}
	return nil
}

func dirFdFollowInvalid(fn string, dirFd int, follow bool) error {
	if dirFd != defaultDirFd && !follow {
		return raise("ValueError", "%s: cannot use dir_fd and follow_symlinks together", fn)
	}
	return nil
}

// have reports whether the platform has a function posixmodule.c tests for (HAVE_FSTATAT and
// such), as posix._have_functions lists them.
func have(name string) bool { return slices.Contains(haveFunctions, name) }
