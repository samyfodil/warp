//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// The process identity setters (posixmodule.c) over hostos.Credentials, the ids as
// _Py_Uid_Converter and _Py_Gid_Converter take them.

func (r *Runtime) credentials() (hostos.Credentials, error) {
	if c, ok := r.hostOS().Proc.(hostos.Credentials); ok {
		return c, nil
	}
	return nil, r.osErr(syscall.ENOSYS)
}

// idCall registers a credentials setter of ids named by kinds ("uid" or "gid").
func idCall(name string, kinds []string, set func(c hostos.Credentials, ids []int) error) {
	posixFn(name, len(kinds), len(kinds), func(r *Runtime, args []Value) (Value, error) {
		ids := make([]int, len(kinds))
		for i, k := range kinds {
			var err error
			if ids[i], err = r.idConverter(args[i], k); err != nil {
				return Value{}, err
			}
		}
		c, err := r.credentials()
		if err != nil {
			return Value{}, err
		}
		if err := set(c, ids); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
}

func lazyInit55() {
	idCall("setuid", []string{"uid"}, func(c hostos.Credentials, ids []int) error { return c.Setuid(ids[0]) })
	idCall("setgid", []string{"gid"}, func(c hostos.Credentials, ids []int) error { return c.Setgid(ids[0]) })
	idCall("seteuid", []string{"uid"}, func(c hostos.Credentials, ids []int) error { return c.Seteuid(ids[0]) })
	idCall("setegid", []string{"gid"}, func(c hostos.Credentials, ids []int) error { return c.Setegid(ids[0]) })
	idCall("setreuid", []string{"uid", "uid"}, func(c hostos.Credentials, ids []int) error { return c.Setreuid(ids[0], ids[1]) })
	idCall("setregid", []string{"gid", "gid"}, func(c hostos.Credentials, ids []int) error { return c.Setregid(ids[0], ids[1]) })
	posixFn("setgroups", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		if !r.sequenceCheck(args[0]) {
			return Value{}, raise("TypeError", "setgroups argument must be a sequence")
		}
		n, err := r.length(args[0])
		if err != nil {
			return Value{}, err
		}
		if n > ngroupsMax {
			return Value{}, raise("ValueError", "too many groups")
		}
		gids := make([]int, n)
		for i := range gids {
			v, err := r.getItem(args[0], Int(int64(i)))
			if err != nil {
				return Value{}, err
			}
			if !isIntLike(r.unwrap(v)) {
				return Value{}, raise("TypeError", "groups must be integers")
			}
			if gids[i], err = r.idConverter(v, "gid"); err != nil {
				return Value{}, err
			}
		}
		c, err := r.credentials()
		if err != nil {
			return Value{}, err
		}
		if err := c.Setgroups(gids); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit55) }
