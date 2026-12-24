package path

import (
	"runtime"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

type modKey struct{}

// Go is require('path')'s functions for Go code holding its paths as Go strings (a JS string's
// WTF-8), each a string a JS caller could pass: resolve still asks process.cwd() as node's does.
type Go struct {
	m   *mod
	win bool
}

// Of is r's path functions for Go code, the path module loaded on first use.
func Of(r *js.Runtime) (*Go, error) {
	m, ok := r.Data(modKey{}).(*mod)
	if !ok {
		if _, err := require.Require(r, ModuleName); err != nil {
			return nil, err
		}
		m = r.Data(modKey{}).(*mod)
	}
	return &Go{m: m, win: runtime.GOOS == "windows"}, nil
}

func unitsOf(parts []string) []units {
	us := make([]units, len(parts))
	for i, p := range parts {
		us[i] = u(p)
	}
	return us
}

// Join is path.join(...parts).
func (g *Go) Join(parts ...string) string {
	if g.win {
		return wtf8.Encode(win32JoinOf(unitsOf(parts)))
	}
	return wtf8.Encode(posixJoinOf(unitsOf(parts)))
}

// Resolve is path.resolve(...parts).
func (g *Go) Resolve(parts ...string) (string, error) {
	us := unitsOf(parts)
	arg := func(i int) (units, error) { return us[i], nil }
	var p units
	var err error
	if g.win {
		p, err = g.m.win32ResolveOf(len(us), arg)
	} else {
		p, err = g.m.posixResolveOf(len(us), arg)
	}
	return wtf8.Encode(p), err
}

// ResolveValue is path.resolve(first, ...rest) for a first argument that is any JS value, checked
// as resolve checks it: only once its loop reaches it, throwing in resolve's node frame. this is the
// receiver of node's call: Module() for path.resolve(...), undefined for a destructured resolve(...).
func (g *Go) ResolveValue(this, first js.Value, rest ...string) (string, error) {
	s, err := g.resolveValue(first, rest)
	if err != nil {
		return "", g.m.throwIn(err, g.win, "resolve", this, g.m.fns[side(g.win)]["resolve"])
	}
	return s, nil
}

// Module is require('path').
func (g *Go) Module() js.Value { return g.m.ns[side(g.win)] }

func (g *Go) resolveValue(first js.Value, rest []string) (string, error) {
	us := unitsOf(rest)
	arg := func(i int) (units, error) {
		if i == 0 {
			return g.m.validateString(first, "paths[0]")
		}
		return us[i-1], nil
	}
	var p units
	var err error
	if g.win {
		p, err = g.m.win32ResolveOf(len(us)+1, arg)
	} else {
		p, err = g.m.posixResolveOf(len(us)+1, arg)
	}
	return wtf8.Encode(p), err
}

// Dirname is path.dirname(p).
func (g *Go) Dirname(p string) string {
	if g.win {
		return wtf8.Encode(win32Dirname(u(p)))
	}
	return wtf8.Encode(posixDirname(u(p)))
}

// Basename is path.basename(p).
func (g *Go) Basename(p string) string {
	us := u(p)
	if g.win {
		return wtf8.Encode(basename(us, nil, false, driveStart(us), isPathSeparator))
	}
	return wtf8.Encode(basename(us, nil, false, 0, isPosixPathSeparator))
}

// BasenameExt is path.basename(p, ext).
func (g *Go) BasenameExt(p, ext string) string {
	us := u(p)
	if g.win {
		return wtf8.Encode(basename(us, u(ext), true, driveStart(us), isPathSeparator))
	}
	return wtf8.Encode(basename(us, u(ext), true, 0, isPosixPathSeparator))
}

// Normalize is path.normalize(p).
func (g *Go) Normalize(p string) string {
	if g.win {
		return wtf8.Encode(win32Normalize(u(p)))
	}
	return wtf8.Encode(posixNormalize(u(p)))
}

// ToNamespacedPath is path.toNamespacedPath(p): p itself on POSIX.
func (g *Go) ToNamespacedPath(p js.Value) (js.Value, error) {
	if g.win {
		return g.m.win32ToNamespacedPath(p)
	}
	return p, nil
}

// IsAbsolute is path.isAbsolute(p).
func (g *Go) IsAbsolute(p string) bool {
	if g.win {
		return win32IsAbsolute(u(p))
	}
	return len(p) > 0 && p[0] == '/'
}
