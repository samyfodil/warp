package runtime

import "github.com/samyfodil/warp/hostos"

// NGROUPS_MAX, setgroups' limit (MAX_GROUPS).
const ngroupsMax = 65536

// getresuid, getresgid, setresuid and setresgid, which Linux has.
func lazyInit54() {
	idCall("setresuid", []string{"uid", "uid", "uid"}, func(c hostos.Credentials, ids []int) error { return c.Setresuid(ids[0], ids[1], ids[2]) })
	idCall("setresgid", []string{"gid", "gid", "gid"}, func(c hostos.Credentials, ids []int) error { return c.Setresgid(ids[0], ids[1], ids[2]) })
	for _, uid := range []bool{true, false} {
		name := "getresgid"
		if uid {
			name = "getresuid"
		}
		posixFn(name, 0, 0, func(r *Runtime, args []Value) (Value, error) {
			c, err := r.credentials()
			if err != nil {
				return Value{}, err
			}
			get := c.Getresgid
			if uid {
				get = c.Getresuid
			}
			a, b, d, err := get()
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return r.newTuple([]Value{r.idValue(uint32(a)), r.idValue(uint32(b)), r.idValue(uint32(d))})
		})
	}
}

func init() { lazyInits = append(lazyInits, lazyInit54) }
