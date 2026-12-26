//go:build linux || darwin

package runtime

import (
	"strings"

	"github.com/samyfodil/warp/hostos"
)

// The pwd and grp modules (Modules/pwdmodule.c, grpmodule.c) over hostos.Users: the user and group
// databases as struct_passwd and struct_group, their strings decoded as file system names.

func (r *Runtime) usersHost() hostos.Users {
	u, _ := r.hostOS().Proc.(hostos.Users)
	return u
}

func (r *Runtime) structPasswd(p *hostos.Passwd) (Value, error) {
	t, err := r.structSeqType("pwd", "struct_passwd", []string{"pw_name", "pw_passwd", "pw_uid", "pw_gid", "pw_gecos", "pw_dir", "pw_shell"})
	if err != nil {
		return Value{}, err
	}
	vals := make([]Value, 0, 7)
	for _, s := range []string{p.Name, p.Passwd} {
		v, err := r.newStr(r.fsDecode(s))
		if err != nil {
			return Value{}, err
		}
		vals = append(vals, r.held(v))
	}
	vals = append(vals, r.idValue(p.UID), r.idValue(p.GID))
	for _, s := range []string{p.Gecos, p.Dir, p.Shell} {
		v, err := r.newStr(r.fsDecode(s))
		if err != nil {
			return Value{}, err
		}
		vals = append(vals, r.held(v))
	}
	return r.newStructSeq(t, vals)
}

func (r *Runtime) structGroup(g *hostos.Group) (Value, error) {
	t, err := r.structSeqType("grp", "struct_group", []string{"gr_name", "gr_passwd", "gr_gid", "gr_mem"})
	if err != nil {
		return Value{}, err
	}
	name, err := r.newStr(r.fsDecode(g.Name))
	if err != nil {
		return Value{}, err
	}
	r.hold(name)
	pass, err := r.newStr(r.fsDecode(g.Passwd))
	if err != nil {
		return Value{}, err
	}
	r.hold(pass)
	mem := make([]Value, len(g.Members))
	for i, m := range g.Members {
		if mem[i], err = r.newStr(r.fsDecode(m)); err != nil {
			return Value{}, err
		}
		r.hold(mem[i])
	}
	ml, err := r.newList(mem)
	if err != nil {
		return Value{}, err
	}
	r.hold(ml)
	return r.newStructSeq(t, []Value{name, pass, r.idValue(g.GID), ml})
}

// idValue is _PyLong_FromUid and _PyLong_FromGid: (uid_t)-1 is -1.
func (r *Runtime) idValue(id uint32) Value {
	if id == 0xffffffff {
		return Int(-1)
	}
	return Int(int64(id))
}

// dbName is a name argument as the database takes it: str only, encoded as a file system name.
func (r *Runtime) dbName(v Value, fn string) (string, error) {
	s, ok := r.strValue(v)
	if !ok {
		return "", raise("TypeError", "%s() argument must be str, not %s", fn, r.typeName(v))
	}
	b, err := r.fsEncode(s)
	if err != nil {
		return "", err
	}
	if strings.IndexByte(b, 0) >= 0 {
		return "", raise("ValueError", "embedded null byte")
	}
	return b, nil
}

func lazyInit76() {
	modFn("pwd", "getpwuid", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getpwuid", args, 1, 1); err != nil {
			return Value{}, err
		}
		uid, err := r.idConverter(args[0], "uid")
		if err != nil {
			if r.errIs(err, "OverflowError") {
				return Value{}, raise("KeyError", "getpwuid(): uid not found")
			}
			return Value{}, err
		}
		var p *hostos.Passwd
		if u := r.usersHost(); u != nil {
			if p, err = u.Getpwuid(uint32(uid)); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		if p == nil {
			return Value{}, raise("KeyError", "getpwuid(): uid not found: %d", uid)
		}
		return r.structPasswd(p)
	})
	modFn("pwd", "getpwnam", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getpwnam", args, 1, 1); err != nil {
			return Value{}, err
		}
		name, err := r.dbName(args[0], "getpwnam")
		if err != nil {
			return Value{}, err
		}
		var p *hostos.Passwd
		if u := r.usersHost(); u != nil {
			if p, err = u.Getpwnam(name); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		if p == nil {
			return Value{}, raise("KeyError", "getpwnam(): name not found: %s", r.repr(args[0]))
		}
		return r.structPasswd(p)
	})
	modFn("pwd", "getpwall", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getpwall", args, 0, 0); err != nil {
			return Value{}, err
		}
		var all []hostos.Passwd
		if u := r.usersHost(); u != nil {
			var err error
			if all, err = u.Getpwall(); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		out := make([]Value, len(all))
		for i := range all {
			v, err := r.structPasswd(&all[i])
			if err != nil {
				return Value{}, err
			}
			out[i] = r.held(v)
		}
		return r.newList(out)
	})
	modFn("grp", "getgrgid", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getgrgid", args, 1, 1); err != nil {
			return Value{}, err
		}
		gid, err := r.idConverter(args[0], "gid")
		if err != nil {
			return Value{}, err
		}
		var g *hostos.Group
		if u := r.usersHost(); u != nil {
			if g, err = u.Getgrgid(uint32(gid)); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		if g == nil {
			return Value{}, raise("KeyError", "getgrgid(): gid not found: %d", gid)
		}
		return r.structGroup(g)
	})
	modFn("grp", "getgrnam", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getgrnam", args, 1, 1); err != nil {
			return Value{}, err
		}
		name, err := r.dbName(args[0], "getgrnam")
		if err != nil {
			return Value{}, err
		}
		var g *hostos.Group
		if u := r.usersHost(); u != nil {
			if g, err = u.Getgrnam(name); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		if g == nil {
			return Value{}, raise("KeyError", "getgrnam(): name not found: %s", r.repr(args[0]))
		}
		return r.structGroup(g)
	})
	modFn("grp", "getgrall", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getgrall", args, 0, 0); err != nil {
			return Value{}, err
		}
		var all []hostos.Group
		if u := r.usersHost(); u != nil {
			var err error
			if all, err = u.Getgrall(); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		out := make([]Value, len(all))
		for i := range all {
			v, err := r.structGroup(&all[i])
			if err != nil {
				return Value{}, err
			}
			out[i] = r.held(v)
		}
		return r.newList(out)
	})
	spec("pwd").consts = func(r *Runtime) ([]moduleConst, error) {
		t, err := r.structSeqType("pwd", "struct_passwd", []string{"pw_name", "pw_passwd", "pw_uid", "pw_gid", "pw_gecos", "pw_dir", "pw_shell"})
		return []moduleConst{{"struct_passwd", t}}, err
	}
	spec("grp").consts = func(r *Runtime) ([]moduleConst, error) {
		t, err := r.structSeqType("grp", "struct_group", []string{"gr_name", "gr_passwd", "gr_gid", "gr_mem"})
		return []moduleConst{{"struct_group", t}}, err
	}
}

func init() { lazyInits = append(lazyInits, lazyInit76) }
