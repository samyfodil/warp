package process

import (
	"errors"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// credentials are process.getuid, geteuid, getgid, getegid and getgroups, where node implements
// POSIX credentials (not on Windows).
func (p *proc) credentials(b *builder) {
	if runtime.GOOS == "windows" {
		return
	}
	r := p.r
	for _, g := range []struct {
		name string
		id   func() int
	}{
		{"getuid", p.h.Proc.Getuid}, {"geteuid", p.h.Proc.Geteuid}, {"getgid", p.h.Proc.Getgid}, {"getegid", p.h.Proc.Getegid},
	} {
		b.method(g.name, g.name, 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(uint32(g.id())) })
	}
	b.method("getgroups", "getgroups", 0, func(js.FunctionCall) (js.Value, error) {
		pc, ok := p.h.Proc.(hostos.ProcControl)
		if !ok {
			return js.Value{}, p.cErrnoException(syscall.ENOSYS, "getgroups")
		}
		groups, err := pc.Getgroups()
		if err != nil {
			return js.Value{}, p.cErrnoException(err, "getgroups")
		}
		// node adds the effective group when the list lacks it.
		egid := p.h.Proc.Getegid()
		out := make([]any, 0, len(groups)+1)
		has := false
		for _, g := range groups {
			out = append(out, uint32(g))
			has = has || g == egid
		}
		if !has {
			out = append(out, uint32(egid))
		}
		return r.ToValue(out)
	})
}

// abort is the native abort, node's Abort(): the native and JavaScript stacks on stderr, then the
// process ended by SIGABRT, on Windows with _exit(134) (eventloop.NativeAbort). Without a loop, the
// script Run is running ends so.
func (p *proc) abort() error {
	if p.loop != nil {
		return p.loop.NativeAbort()
	}
	ee := &eventloop.ExitError{Code: 134}
	if !isWindows {
		ee.Signal = int(syscall.SIGABRT)
	}
	return &js.EngineError{Err: ee}
}

// chdir is the native chdir.
func (p *proc) chdir(dir string) error {
	if err := p.st.Chdir(dir); err != nil {
		wd, _ := p.st.Cwd() // only for the message, as node's uv_cwd is
		return builtin.UVException(p.r, err, "chdir", wd, dir)
	}
	return nil
}

// ownProcessState is bootstrap/switches/does_own_process_state.js: abort, umask, chdir, cwd and the
// credential setters.
func (p *proc) ownProcessState(b *builder) {
	r := p.r
	if b.err != nil {
		return
	}
	n, err := p.natives()
	if err != nil {
		b.err = err
		return
	}
	b.set("abort", n.fn[nAbort])
	b.jsMethod("umask", "wrappedUmask", 1, func(call js.FunctionCall) (js.Value, error) {
		mask := call.Argument(0)
		if mask.IsUndefined() {
			old := p.h.Proc.Umask(0)
			p.h.Proc.Umask(old)
			return r.ToValue(old)
		}
		m, err := parseFileMode(r, mask, "mask")
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(p.h.Proc.Umask(int(m)))
	})
	b.jsMethod("chdir", "wrappedChdir", 1, func(call js.FunctionCall) (js.Value, error) {
		dir := call.Argument(0)
		if err := nerrors.ValidateString(r, dir, "directory"); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, p.chdir(dir.String())
	})
	b.jsMethod("cwd", "wrappedCwd", 0, func(js.FunctionCall) (js.Value, error) {
		wd, err := p.st.Cwd()
		if err != nil {
			return js.Value{}, builtin.UVException(r, err, "uv_cwd", "", "")
		}
		return r.ToValue(wd)
	})
	if runtime.GOOS == "windows" {
		return
	}
	b.jsMethod("initgroups", "initgroups", 2, p.initgroups)
	b.jsMethod("setgroups", "setgroups", 1, p.setgroups)
	for _, s := range []struct {
		name, kind string
		set        func(hostos.Credentials, int) error
	}{
		{"setegid", "Group", hostos.Credentials.Setegid},
		{"seteuid", "User", hostos.Credentials.Seteuid},
		{"setgid", "Group", hostos.Credentials.Setgid},
		{"setuid", "User", hostos.Credentials.Setuid},
	} {
		b.jsMethod(s.name, "", 1, func(call js.FunctionCall) (js.Value, error) {
			id := call.Argument(0)
			if err := validateID(r, id, "id"); err != nil {
				return js.Value{}, err
			}
			var n int
			var ok bool
			if s.kind == "User" {
				n, ok = p.uidOf(id)
			} else {
				n, ok = p.gidOf(id)
			}
			if !ok {
				return js.Value{}, unknownCredential(r, s.kind, id)
			}
			c, has := p.h.Proc.(hostos.Credentials)
			if !has {
				return js.Value{}, p.cErrnoException(syscall.EPERM, s.name)
			}
			if err := s.set(c, n); err != nil {
				return js.Value{}, p.cErrnoException(err, s.name)
			}
			return js.Value{}, nil
		})
	}
}

// validateID is the credential setters' check: a uint32 number or a string.
func validateID(r *js.Runtime, id js.Value, name string) error {
	if id.IsNumber() {
		return nerrors.ValidateUint32(r, id, name, false)
	}
	if !id.IsString() {
		return nerrors.ArgType(r, name, []string{"number", "string"}, id)
	}
	return nil
}

func unknownCredential(r *js.Runtime, kind string, id js.Value) error {
	return nerrors.ThrowNew(r, "", "ERR_UNKNOWN_CREDENTIAL", kind, id)
}

func (p *proc) uidOf(id js.Value) (int, bool) {
	if id.IsNumber() {
		n, _ := id.ToInteger()
		return int(uint32(n)), true
	}
	u, ok := p.h.Proc.(hostos.Users)
	if !ok {
		return 0, false
	}
	pw, err := u.Getpwnam(id.String())
	if err != nil || pw == nil {
		return 0, false
	}
	return int(pw.UID), true
}

func (p *proc) gidOf(id js.Value) (int, bool) {
	if id.IsNumber() {
		n, _ := id.ToInteger()
		return int(uint32(n)), true
	}
	u, ok := p.h.Proc.(hostos.Users)
	if !ok {
		return 0, false
	}
	gr, err := u.Getgrnam(id.String())
	if err != nil || gr == nil {
		return 0, false
	}
	return int(gr.GID), true
}

// initgroups is process.initgroups(user, extraGroup): the group access list of user, from the group
// database, plus extraGroup.
func (p *proc) initgroups(call js.FunctionCall) (js.Value, error) {
	r := p.r
	user, extra := call.Argument(0), call.Argument(1)
	if err := validateID(r, user, "user"); err != nil {
		return js.Value{}, err
	}
	if err := validateID(r, extra, "extraGroup"); err != nil {
		return js.Value{}, err
	}
	users, ok := p.h.Proc.(hostos.Users)
	name := user.String()
	if user.IsNumber() {
		n, _ := user.ToInteger()
		var pw *hostos.Passwd
		if ok {
			pw, _ = users.Getpwuid(uint32(n))
		}
		if pw == nil {
			return js.Value{}, unknownCredential(r, "User", user)
		}
		name = pw.Name
	}
	gid, found := p.gidOf(extra)
	if !found {
		return js.Value{}, unknownCredential(r, "Group", extra)
	}
	gids := []int{gid}
	if ok {
		all, err := users.Getgrall()
		if err != nil {
			return js.Value{}, p.cErrnoException(err, "initgroups")
		}
		for _, g := range all {
			if int(g.GID) == gid {
				continue
			}
			for _, m := range g.Members {
				if m == name {
					gids = append(gids, int(g.GID))
					break
				}
			}
		}
	}
	c, has := p.h.Proc.(hostos.Credentials)
	if !has {
		return js.Value{}, p.cErrnoException(syscall.EPERM, "initgroups")
	}
	if err := c.Setgroups(gids); err != nil {
		return js.Value{}, p.cErrnoException(err, "initgroups")
	}
	return js.Value{}, nil
}

// setgroups is process.setgroups(groups).
func (p *proc) setgroups(call js.FunctionCall) (js.Value, error) {
	r := p.r
	groups := call.Argument(0)
	if err := nerrors.ValidateArray(r, groups, "groups", 0); err != nil {
		return js.Value{}, err
	}
	items, err := r.Iterate(groups)
	if err != nil {
		return js.Value{}, err
	}
	gids := make([]int, len(items))
	for i, g := range items {
		if err := validateID(r, g, "groups["+strconv.Itoa(i)+"]"); err != nil {
			return js.Value{}, err
		}
	}
	for i, g := range items {
		gid, ok := p.gidOf(g)
		if !ok {
			return js.Value{}, unknownCredential(r, "Group", g)
		}
		gids[i] = gid
	}
	c, has := p.h.Proc.(hostos.Credentials)
	if !has {
		return js.Value{}, p.cErrnoException(syscall.EPERM, "setgroups")
	}
	if err := c.Setgroups(gids); err != nil {
		return js.Value{}, p.cErrnoException(err, "setgroups")
	}
	return js.Value{}, nil
}

var octalMode = regexp.MustCompile(`^[0-7]+$`)

// parseFileMode is lib/internal/validators.js's parseFileMode: a uint32, or an octal string.
func parseFileMode(r *js.Runtime, v js.Value, name string) (uint32, error) {
	if v.IsString() {
		s := v.String()
		if !octalMode.MatchString(s) {
			return 0, nerrors.ArgValue(r, name, v, "must be a 32-bit unsigned integer or an octal string")
		}
		n, err := strconv.ParseUint(s, 8, 64)
		if err != nil || n > 0xffffffff {
			f, ferr := r.ToValue(float64(n))
			if ferr != nil {
				return 0, ferr
			}
			return 0, nerrors.ValidateUint32(r, f, name, false)
		}
		return uint32(n), nil
	}
	if err := nerrors.ValidateUint32(r, v, name, false); err != nil {
		return 0, err
	}
	n, err := v.ToInteger()
	return uint32(n), err
}

// cErrnoException is node's C++ ErrnoException(errno, syscall): "<CODE>, <strerror>", with the
// positive errno, the code and the syscall.
func (p *proc) cErrnoException(err error, syscallName string) error {
	r := p.r
	var no syscall.Errno
	if !errors.As(err, &no) {
		no = syscall.EIO
	}
	code := builtin.ErrnoName(int(no))
	msg := no.Error()
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	e, rerr := r.NewError("Error", code+", "+msg)
	if rerr != nil {
		return rerr
	}
	for _, kv := range []struct {
		k string
		v any
	}{{"errno", int(no)}, {"code", code}, {"syscall", syscallName}} {
		if rerr := e.Set(kv.k, kv.v); rerr != nil {
			return rerr
		}
	}
	return r.Throw(e)
}
